package harness

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/allotroper/floqex/api/app/models/core_app"
	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrAPIUnsupported = errors.New("harness: published capabilities unavailable to API keys")
var ErrConversationBusy = errors.New("harness: conversation has an unfinished turn")

type APIRequest struct {
	RequestID      string
	Query          string
	ConversationID string
}

type APIResult struct {
	RunID          string `json:"run_id"`
	ConversationID string `json:"conversation_id,omitempty"`
	Status         string `json:"status"`
	Async          bool   `json:"-"`
	Answer         string `json:"answer,omitempty"`
	ErrorCode      string `json:"error_code,omitempty"`
}

func apiMember(db *gorm.DB, scope model.Scope) (model.Scope, error) {
	p, err := apikey.AuthorizeRun(db, scope.UserID, scope.WorkspaceID, scope.AppID)
	if errors.Is(err, apikey.ErrDenied) || (err == nil && p.AppMode != core_app.AppModeHarness) {
		return model.Scope{}, ErrDenied
	}
	if err != nil {
		return model.Scope{}, err
	}
	scope.UserID = p.UserID
	return scope, nil
}

func prepareAPIChat(tx *gorm.DB, r model.Run, session *model.AgentSession, id string) (string, error) {
	if id == "" {
		// Allocate only after idempotency checks. A retry of the first turn
		// without a conversation ID must resolve to the original session.
		id = snowflake.GetStringID()
		session.ConversationID = &id
		return "", nil
	}
	// API conversations have no Plaza row. Lock the first session instead,
	// then check for an unfinished turn in a fresh statement under that lock.
	var first struct{ RunID string }
	err := conversationTurns(tx, r, id).Select("s.run_id").Order("s.run_id").
		Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "s"}}).Take(&first).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrDenied
	}
	if err != nil {
		return "", err
	}
	session.ConversationID = &id
	return chatHistory(tx, r, id)
}

// SubmitAPI only enqueues. A replay also returns just the receipt.
func (s *Service) SubmitAPI(ctx context.Context, scope model.Scope, requestID, query string) (APIResult, error) {
	run, _, err := s.submitAPI(ctx, scope, APIRequest{RequestID: requestID, Query: query})
	return run, err
}

func (s *Service) submitAPI(ctx context.Context, scope model.Scope, in APIRequest) (APIResult, *agentState, error) {
	r, err := s.submitAgent(ctx, scope, model.OriginAPI, Submission{
		RequestID: in.RequestID, Query: in.Query, ConversationID: in.ConversationID,
	})
	if err != nil {
		return APIResult{}, nil, err
	}
	// Both the conversation and the delivery mode belong to the original
	// submission, even if the app has been republished since then.
	session, state, err := loadState(s.db.WithContext(ctx), r.ID)
	if err != nil {
		return APIResult{}, nil, err
	}
	run := APIResult{RunID: r.ID, Status: r.Status}
	if session.ConversationID != nil {
		run.ConversationID = *session.ConversationID
	}
	return run, state, nil
}

// RunAPI starts a standalone conversation.
func (s *Service) RunAPI(ctx context.Context, scope model.Scope, requestID, query string, onStart func(runID string) error, onText func(text string) error) (APIResult, error) {
	var start func(string, string) error
	if onStart != nil {
		start = func(id, _ string) error { return onStart(id) }
	}
	return s.RunAPIChat(ctx, scope, APIRequest{RequestID: requestID, Query: query}, start, onText)
}

// RunAPIChat starts or continues a key-owned conversation. Disconnecting
// stops this reader, leaving the durable job to its worker.
func (s *Service) RunAPIChat(ctx context.Context, scope model.Scope, in APIRequest, onStart func(runID, conversationID string) error, onText func(text string) error) (APIResult, error) {
	run, state, err := s.submitAPI(ctx, scope, in)
	if err != nil {
		return APIResult{}, err
	}
	if state.Config.Async {
		// A completed replay is still a submission. Reading its answer or
		// error code requires the separate runs:read permission.
		run.Async = true
		return run, nil
	}
	db := s.db.WithContext(ctx)
	var previewStep string
	if state.Config.Stream && onStart != nil {
		if _, err := apiMember(db, scope); err != nil {
			return APIResult{}, err
		}
		if err := onStart(run.RunID, run.ConversationID); err != nil {
			return APIResult{}, err
		}
		// A tool-capable turn may contain a private plan or assignment.
		// Only a single, tool-free root turn can be previewed before commit.
		root := state.Config.RootRole
		if onText != nil && state.Flows == nil && !root.AllowTemporary && !root.AllowSkillDrafts && len(state.Config.Delegations) == 0 &&
			len(root.MCPBindings) == 0 && len(root.SkillBindings) == 0 && len(state.Personal) == 0 {
			previewStep = state.FirstStep
		}
	} else {
		onText = nil
	}
	tick := time.NewTicker(120 * time.Millisecond)
	defer tick.Stop()
	checked := time.Now()
	var sent string
	for {
		out, err := s.apiOutput(ctx, scope, run.RunID, previewStep)
		if err != nil {
			return APIResult{}, err
		}
		done := out.Status != Queued && out.Status != Running
		text := out.Preview
		if done {
			text = out.Answer
		}
		// Never append a different attempt to a partially emitted response.
		// The terminal event always carries the authoritative committed answer.
		delta, matches := strings.CutPrefix(text, sent)
		emit := onText != nil && matches && delta != ""
		if emit || (!done && time.Since(checked) >= time.Second) {
			if _, err := apiMember(db, scope); err != nil {
				return APIResult{}, err
			}
			checked = time.Now()
		}
		if emit {
			if err := onText(delta); err != nil {
				return APIResult{}, err
			}
			sent = text
		}
		if done {
			// A slow client may have held the last write across a revocation.
			if _, err := apiMember(db, scope); err != nil {
				return APIResult{}, err
			}
			return out.APIResult, nil
		}
		select {
		case <-ctx.Done():
			return APIResult{}, ctx.Err()
		case <-tick.C:
		}
	}
}

// APIResult is called after authenticating runs:read. This permission can be
// granted independently of agents:run, so do not use the worker's run guard.
func (s *Service) APIResult(ctx context.Context, scope model.Scope, runID string) (APIResult, error) {
	out, err := s.apiOutput(ctx, scope, runID, "")
	return out.APIResult, err
}

type apiOutput struct {
	APIResult
	Preview string
}

func (s *Service) apiOutput(ctx context.Context, scope model.Scope, runID, previewStep string) (apiOutput, error) {
	if !validID(runID) || !validID(scope.UserID) || !validID(scope.AppID) || !validID(scope.WorkspaceID) {
		return apiOutput{}, ErrDenied
	}
	q := s.db.WithContext(ctx).Table("harness_runs AS r").
		Joins("JOIN harness_sessions AS s ON s.run_id = r.id").
		Where("r.origin = ? AND r.workspace_id = ? AND r.app_id = ? AND r.user_id = ? AND r.id = ?", model.OriginAPI, scope.WorkspaceID, scope.AppID, scope.UserID, runID)
	columns := "r.id AS run_id, s.conversation_id, r.status, r.error_code, CASE WHEN r.status = ? THEN s.answer ELSE '' END AS answer"
	if previewStep != "" {
		columns += ", t.public_text AS preview"
		q = q.Joins("LEFT JOIN harness_steps AS t ON t.run_id = r.id AND t.id = ? AND t.position = 0 AND t.kind = ? AND t.status = ? AND t.lease_until > "+clock(q), previewStep, turnStep, Running)
	}
	var v apiOutput
	err := q.Select(columns, Succeeded).Take(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apiOutput{}, ErrDenied
	}
	return v, err
}
