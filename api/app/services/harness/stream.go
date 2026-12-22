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
	Position int    `json:"position"`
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
		if r.Revision != previous.Revision {
			refresh = true
			return nil
		}
		if previous.PreviewsHidden {
			return nil
		}
		var steps []model.Step
		if err := tx.Select("position", "public_text", "public_thinking").Where("run_id=? AND status=?", r.ID, Running).
			Order("position").Find(&steps).Error; err != nil {
			return err
		}
		for _, step := range steps {
			if step.Position < 0 || step.Position >= len(previous.Steps) || previous.Steps[step.Position].Position != step.Position {
				return ErrCheckpoint
			}
			old := previous.Steps[step.Position]
			thought, okThinking := strings.CutPrefix(step.PublicThinking, old.Thinking)
			part, ok := strings.CutPrefix(step.PublicText, old.Text)
			if !ok || !okThinking {
				refresh = true
				return nil
			}
			if thought != "" {
				deltas = append(deltas, StepDelta{Position: step.Position, Text: thought, Thinking: true})
			}
			if part != "" {
				deltas = append(deltas, StepDelta{Position: step.Position, Text: part})
			}
		}
		return nil
	})
	return
}
