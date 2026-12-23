package harness

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	model "github.com/allotroper/floqex/api/app/models/harness"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"gorm.io/gorm"
)

// Some compatible providers put reasoning blocks in the public text channel.
// Keep incomplete tags private across chunks, including nested reasoning blocks.
var reasoningTag = regexp.MustCompile(`(?i)<(/?)(think|thinking|reasoning|analysis)(?:\s[^<>]*)?>`)

// PublicText removes provider reasoning blocks before publishing answer text.
func PublicText(raw string, final bool) string {
	if !strings.Contains(raw, "<") {
		return raw
	}
	if !final {
		i := strings.LastIndexByte(raw, '<')
		tail := raw[i+1:]
		if !strings.Contains(tail, ">") {
			name, _, _ := strings.Cut(strings.TrimPrefix(tail, "/"), " ")
			if j := strings.IndexAny(name, "\t\r\n"); j >= 0 {
				name = name[:j]
			}
			for _, tag := range []string{"think", "thinking", "reasoning", "analysis"} {
				if len(name) <= len(tag) && strings.EqualFold(name, tag[:len(name)]) {
					raw = raw[:i]
					break
				}
			}
		}
	}
	var visible strings.Builder
	var stack []string
	for {
		loc := reasoningTag.FindStringSubmatchIndex(raw)
		if loc == nil {
			if len(stack) == 0 {
				visible.WriteString(raw)
			}
			return visible.String()
		}
		if len(stack) == 0 {
			visible.WriteString(raw[:loc[0]])
		}
		name := raw[loc[4]:loc[5]]
		if loc[2] == loc[3] {
			stack = append(stack, name)
		} else if n := len(stack); n > 0 && strings.EqualFold(stack[n-1], name) {
			stack = stack[:n-1]
		}
		raw = raw[loc[1]:]
	}
}

// The API and worker can run on different hosts. Coalesce previews in the
// leased step, independently of command revisions, receipts and checkpoints.
// Only finish() can promote a complete validated turn to a successful result.
func generateTurn(ctx context.Context, db *gorm.DB, l *lease, a *agentState, req llm.Request, generate StreamGenerator) (llm.Turn, error) {
	ctx, cancel := context.WithCancel(ctx)
	type chunk struct {
		text     string
		thinking bool
	}
	chunks := make(chan chunk)
	emit := func(thinking bool) func(string) error {
		return func(text string) error {
			select {
			case chunks <- chunk{text: text, thinking: thinking}:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	done := make(chan struct{})
	var turn llm.Turn
	var generationErr error
	go func() {
		defer close(done)
		turn, generationErr = generate(ctx, db.WithContext(ctx), req, emit(false), emit(true))
	}()
	defer func() {
		cancel()
		<-done
	}()

	tick := time.NewTicker(90 * time.Millisecond)
	defer tick.Stop()
	lastReferenceCheck := time.Now()
	var raw, thinking strings.Builder
	var sent, flushed, sentThinking int
	for {
		select {
		case <-ctx.Done():
			return llm.Turn{}, ctx.Err()
		case piece := <-chunks:
			dst := &raw
			if piece.thinking {
				dst = &thinking
			}
			if len(piece.text) > (128<<10)-dst.Len() {
				return llm.Turn{}, errBudget
			}
			if !utf8.ValidString(piece.text) || strings.ContainsRune(piece.text, 0) {
				return llm.Turn{}, errModel
			}
			dst.WriteString(piece.text)
		case now := <-tick.C:
			var text string
			if raw.Len() != flushed {
				flushed = raw.Len()
				text = PublicText(raw.String(), false)
			}
			// An unbounded round may stay silent indefinitely. Revoking a
			// published dependency must still interrupt the upstream request.
			changed := !a.privateTurns() && (len(text) > sent || thinking.Len() > sentThinking)
			if !changed && ((len(a.References) == 0 && a.Flows == nil) || now.Sub(lastReferenceCheck) < time.Second) {
				continue
			}
			if err := a.checkReferences(db, l.run.Scope); err != nil {
				return llm.Turn{}, err
			}
			lastReferenceCheck = now
			if !changed {
				continue
			}
			updates := map[string]any{}
			if len(text) > sent {
				updates["public_text"] = text
				sent = len(text)
			}
			if thinking.Len() > sentThinking {
				updates["public_thinking"] = thinking.String()
				sentThinking = thinking.Len()
			}
			if err := one(l.owned(db).UpdateColumns(updates)); err != nil {
				return llm.Turn{}, err
			}
		case <-done:
			if generationErr != nil {
				return llm.Turn{}, generationErr
			}
			if !utf8.ValidString(turn.Text) || strings.ContainsRune(turn.Text, 0) || raw.Len() > 0 && raw.String() != turn.Text {
				return llm.Turn{}, errModel
			}
			turn.Text = PublicText(turn.Text, true)
			if !a.privateTurns() {
				l.finalThinking = thinking.String()
			}
			return turn, nil
		}
	}
}

type StepDelta struct {
	StepSource
	Text     string `json:"text"`
	Thinking bool   `json:"-"`
}

// Preview reads only active output between structural changes. A new attempt,
// pause, delegation or terminal state always requires a fresh full snapshot.
func (s *Service) Preview(ctx context.Context, scope model.Scope, previous RunView) (deltas []StepDelta, refresh bool, err error) {
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r, err := agentRun(tx, scope, previous.RunID, "SHARE")
		if err != nil {
			return err
		}
		deltas, refresh, err = previous.changes(tx, r)
		return err
	})
	return
}

// Both delivery channels use one cursor. Replacing a snapshot also resets
// accumulated deltas after a retry, a lease change or a parallel completion.
func (v RunView) changes(tx *gorm.DB, r model.Run) ([]StepDelta, bool, error) {
	if r.Revision != v.Revision || r.Status != v.Status {
		return nil, true, nil
	}
	if v.PreviewsHidden || (v.IncludeSteps != nil && (!*v.IncludeSteps || !v.Stream)) {
		return nil, false, nil
	}
	var steps []model.Step
	if err := tx.Select("position", "public_text", "public_thinking").Where("run_id=? AND status=? AND kind=?", r.ID, Running, turnStep).
		Order("position").Find(&steps).Error; err != nil {
		return nil, false, err
	}
	var deltas []StepDelta
	for _, step := range steps {
		if step.Position < 0 || step.Position >= len(v.Steps) || v.Steps[step.Position].Position != step.Position {
			return nil, false, ErrCheckpoint
		}
		old := v.Steps[step.Position]
		thought, okThinking := strings.CutPrefix(step.PublicThinking, old.Thinking)
		part, ok := strings.CutPrefix(step.PublicText, old.Text)
		if !ok || !okThinking {
			return nil, true, nil
		}
		if thought != "" {
			deltas = append(deltas, StepDelta{StepSource: old.StepSource, Text: thought, Thinking: true})
		}
		if part != "" {
			deltas = append(deltas, StepDelta{StepSource: old.StepSource, Text: part})
		}
	}
	return deltas, false, nil
}

type RunEvent struct {
	RunID string `json:"run_id"`
	Type  string `json:"type"`
	Data  any    `json:"data"`
}

// CompletedSteps follows a snapshot, including when a step finished between
// two reads without any deltas. Siblings can finish out of position order.
// Reconnecting starts a fresh cursor, with the same run ID and positions.
func (v RunView) CompletedSteps(sent map[int]bool) []RunEvent {
	if v.IncludeSteps == nil || !*v.IncludeSteps || !v.Stream {
		return nil
	}
	var events []RunEvent
	for _, step := range v.Steps {
		if step.Status != Succeeded || sent[step.Position] {
			continue
		}
		sent[step.Position] = true
		result := step.StepContent
		result.Thinking = ""
		events = append(events, RunEvent{RunID: v.RunID, Type: "step.completed", Data: result})
	}
	return events
}

// A reconnect starts with the same metadata, even if the run already ended.
type RunStarted struct {
	RunID          string `json:"run_id"`
	ConversationID string `json:"conversation_id,omitempty"`
	IncludeSteps   *bool  `json:"include_steps,omitempty"`
}

func (v RunView) InFlight() bool {
	return v.Status == Running || v.Status == Queued
}

// WaitPlaza waits outside the submission transaction. A disconnect stops the
// reader only. An approval or pause must return control to the user.
func (s *Service) WaitPlaza(ctx context.Context, scope model.Scope, v RunView) (RunView, error) {
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for v.InFlight() {
		select {
		case <-ctx.Done():
			return RunView{}, ctx.Err()
		case <-tick.C:
		}
		err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			r, err := agentRun(tx, scope, v.RunID, "SHARE")
			if err != nil || r.Status == Running || r.Status == Queued {
				return err
			}
			return v.load(tx, r)
		})
		if err != nil {
			return RunView{}, err
		}
	}
	return v, nil
}

func (v *RunView) ApplyDelta(d StepDelta) RunEvent {
	kind := "step.delta"
	if d.Thinking {
		kind = "step.thinking"
		v.Steps[d.Position].Thinking += d.Text
	} else {
		v.Steps[d.Position].Text += d.Text
	}
	return RunEvent{RunID: v.RunID, Type: kind, Data: d}
}

// Only a direct root answer is safe to emit before commit. Tool selection,
// delegation and workflows can replace or reject the model's draft.
func (a *agentState) answerPreviewStep() string {
	root := a.Config.RootRole
	if a.Flows != nil || root.AllowTemporary || root.AllowSkillDrafts || len(a.Config.Delegations) != 0 ||
		len(root.MCPBindings) != 0 || len(root.SkillBindings) != 0 || len(a.Personal) != 0 {
		return ""
	}
	return a.FirstStep
}

// AnswerPreview reads only the server-selected final answer candidate.
// A revision change requires a fresh authenticated snapshot.
func (s *Service) AnswerPreview(ctx context.Context, scope model.Scope, previous RunView) (text string, refresh bool, err error) {
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r, err := agentRun(tx, scope, previous.RunID, "SHARE")
		if err != nil {
			return err
		}
		refresh = r.Revision != previous.Revision || r.Status != previous.Status
		if refresh || previous.previewStep == "" || previous.PreviewsHidden {
			return nil
		}
		return tx.Model(&model.Step{}).Select("public_text").
			Where("id=? AND run_id=? AND position=0 AND kind=? AND status=? AND lease_until > "+clock(tx), previous.previewStep, r.ID, turnStep, Running).
			Scan(&text).Error
	})
	return
}
