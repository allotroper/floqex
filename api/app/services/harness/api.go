package harness

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/allotroper/floqex/api/app/models/core_app"
	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrAPIUnsupported = errors.New("harness: published capabilities unavailable to API keys")
var ErrAPIPersonalMCP = fmt.Errorf("%w: personal MCP credential", ErrAPIUnsupported)
var ErrAPISkillDrafts = fmt.Errorf("%w: creating skill drafts", ErrAPIUnsupported)
var ErrAPISkillScript = fmt.Errorf("%w: skill scripts", ErrAPIUnsupported)
var ErrConversationBusy = errors.New("harness: conversation has an unfinished turn")

type APIRequest struct {
	Attachments    attachments.Inputs
	RequestID      string
	Query          string
	ConversationID string
}

// APIStream describes one reader. Its callbacks are never stored in the run.
type APIStream struct {
	Configure func(includeSteps bool)
	Event     func(RunEvent) error
	Start     func(runID, conversationID string) error
	Delta     func(text string) error
	Progress  func(completedSteps int) error
}

type APIResult struct {
	IncludeSteps   *bool         `json:"include_steps,omitempty" gorm:"-"`
	Steps          []StepContent `json:"steps,omitempty" gorm:"-"`
	RunID          string        `json:"run_id"`
	ConversationID string        `json:"conversation_id,omitempty"`
	Status         string        `json:"status"`
	Async          bool          `json:"-"`
	Answer         string        `json:"answer,omitempty"`
	ErrorCode      string        `json:"error_code,omitempty"`
	*APIMCPError   `gorm:"-"`
	Approvals      []APIApproval `json:"approvals,omitempty" gorm:"-"`
}

func apiMember(db *gorm.DB, scope model.Scope) (model.Scope, error) {
	return apiAccess(db, scope, apikey.AuthorizeRun)
}

type apiGrant func(db *gorm.DB, keyID, workspaceID, appID string) (apikey.Principal, error)

func apiAccess(db *gorm.DB, scope model.Scope, authorize apiGrant) (model.Scope, error) {
	p, err := authorize(db, scope.UserID, scope.WorkspaceID, scope.AppID)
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
	if err != nil {
		return APIResult{}, err
	}
	return s.withApprovals(ctx, scope, run)
}

func (s *Service) submitAPI(ctx context.Context, scope model.Scope, in APIRequest) (APIResult, *agentState, error) {
	r, err := s.submitAgent(ctx, scope, model.OriginAPI, Submission{
		Attachments: in.Attachments, RequestID: in.RequestID, Query: in.Query, ConversationID: in.ConversationID,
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
	run := APIResult{RunID: r.ID, Status: r.Status, IncludeSteps: state.Config.IncludeSteps}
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
	return s.RunAPIChat(ctx, scope, APIRequest{RequestID: requestID, Query: query}, APIStream{Start: start, Delta: onText})
}

// RunAPIChat starts or continues a key-owned conversation. Disconnecting
// stops this reader, leaving the durable job to its worker.
func (s *Service) RunAPIChat(ctx context.Context, scope model.Scope, in APIRequest, stream APIStream) (APIResult, error) {
	run, state, err := s.submitAPI(ctx, scope, in)
	if err != nil {
		return APIResult{}, err
	}
	if state.Config.Async {
		// A completed replay is still a submission. Reading its answer or
		// error code requires the separate runs:read permission.
		run.Async = true
		return s.withApprovals(ctx, scope, run)
	}
	return s.watchAPI(ctx, scope, run, state, apikey.AuthorizeRun, stream)
}

// ResumeAPIStream attaches a reader to an existing run without submitting a
// turn or dispatching a tool. Only an approved decision can use runs:approve.
// Non-streaming snapshots leave Start untouched for the usual JSON response.
func (s *Service) ResumeAPIStream(ctx context.Context, scope model.Scope, runID, grant string, stream APIStream) (APIResult, error) {
	var authorize apiGrant
	switch grant {
	case apikey.ScopeRunsRead:
		authorize = apikey.AuthorizeRunRead
	case apikey.ScopeRunsApprove:
		authorize = apikey.AuthorizeApproval
	default:
		return APIResult{}, ErrDenied
	}
	// Use the same ownership predicate as the live output. Read the original
	// snapshot once, keeping the answer and error out of this initial lookup.
	q, err := s.apiRunQuery(ctx, scope, runID)
	if err != nil {
		return APIResult{}, err
	}
	var snapshot struct{ ConversationID, State string }
	if err := q.Select("s.conversation_id, s.state").Take(&snapshot).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return APIResult{}, ErrDenied
		}
		return APIResult{}, err
	}
	state, err := decodeState(snapshot.State)
	if err != nil {
		return APIResult{}, err
	}
	if !state.Config.Stream || state.Config.Async {
		return APIResult{}, nil
	}
	run := APIResult{RunID: runID, ConversationID: snapshot.ConversationID}
	return s.watchAPI(ctx, scope, run, state, authorize, stream)
}

func (s *Service) watchAPI(ctx context.Context, scope model.Scope, run APIResult, state *agentState, authorize apiGrant, stream APIStream) (APIResult, error) {
	db := s.db.WithContext(ctx)
	var previewStep string
	if state.Config.Stream && stream.Start != nil {
		if _, err := apiAccess(db, scope, authorize); err != nil {
			return APIResult{}, err
		}
		if state.Config.IncludeSteps != nil {
			stream.Progress = nil // Legacy Accept parameters cannot override the release.
			if stream.Configure != nil {
				stream.Configure(*state.Config.IncludeSteps)
			}
		}
		if err := stream.Start(run.RunID, run.ConversationID); err != nil {
			return APIResult{}, err
		}
		if state.Config.IncludeSteps != nil && *state.Config.IncludeSteps && stream.Event != nil {
			return s.watchAPISteps(ctx, scope, run.RunID, authorize, stream.Event)
		}
		if stream.Delta != nil {
			previewStep = state.answerPreviewStep()
			if previewStep != "" {
				stream.Progress = nil
			}
		}
	} else {
		stream = APIStream{}
	}
	tick := time.NewTicker(120 * time.Millisecond)
	defer tick.Stop()
	checked := time.Now()
	var sent string
	var completed int
	for {
		out, err := s.apiOutput(ctx, scope, run.RunID, previewStep, stream.Progress != nil)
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
		emit := stream.Delta != nil && matches && delta != ""
		progress := !done && stream.Progress != nil && out.CompletedSteps > completed
		if emit || progress || (!done && time.Since(checked) >= time.Second) {
			if _, err := apiAccess(db, scope, authorize); err != nil {
				return APIResult{}, err
			}
			checked = time.Now()
		}
		if progress {
			if err := stream.Progress(out.CompletedSteps); err != nil {
				return APIResult{}, err
			}
			completed = out.CompletedSteps
		}
		if emit {
			if err := stream.Delta(delta); err != nil {
				return APIResult{}, err
			}
			sent = text
		}
		if done {
			// A slow client may have held the last write across a revocation.
			if _, err := apiAccess(db, scope, authorize); err != nil {
				return APIResult{}, err
			}
			if state.Config.IncludeSteps != nil && *state.Config.IncludeSteps {
				return s.APIResult(ctx, scope, run.RunID)
			}
			out.IncludeSteps = state.Config.IncludeSteps
			return s.completeAPIResult(ctx, scope, out.APIResult)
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
	v := RunView{RunID: runID}
	_, _, err := s.apiChanges(ctx, scope, &v)
	if err != nil {
		return APIResult{}, err
	}
	return s.completeAPIResult(ctx, scope, v.apiResult())
}

type apiOutput struct {
	APIResult
	Preview        string
	CompletedSteps int
}

func (s *Service) apiRunQuery(ctx context.Context, scope model.Scope, runID string) (*gorm.DB, error) {
	if !validID(runID) || !validID(scope.UserID) || !validID(scope.AppID) || !validID(scope.WorkspaceID) {
		return nil, ErrDenied
	}
	return s.db.WithContext(ctx).Table("harness_runs AS r").
		Joins("JOIN harness_sessions AS s ON s.run_id = r.id").
		Where("r.origin = ? AND r.workspace_id = ? AND r.app_id = ? AND r.user_id = ? AND r.id = ?", model.OriginAPI, scope.WorkspaceID, scope.AppID, scope.UserID, runID), nil
}

func (s *Service) apiOutput(ctx context.Context, scope model.Scope, runID, previewStep string, progress bool) (apiOutput, error) {
	q, err := s.apiRunQuery(ctx, scope, runID)
	if err != nil {
		return apiOutput{}, err
	}
	columns := "r.id AS run_id, s.conversation_id, r.status, r.error_code, CASE WHEN r.status = ? THEN s.answer ELSE '' END AS answer"
	args := []any{Succeeded}
	if progress {
		// Count committed steps from this run in the same snapshot. Do not
		// select any plan, role, tool, parameter or private output.
		columns += ", (SELECT COUNT(*) FROM harness_steps done WHERE done.run_id = r.id AND done.status = ?) AS completed_steps"
		args = append(args, Succeeded)
	}
	if previewStep != "" {
		columns += ", t.public_text AS preview"
		q = q.Joins("LEFT JOIN harness_steps AS t ON t.run_id = r.id AND t.id = ? AND t.position = 0 AND t.kind = ? AND t.status = ? AND t.lease_until > "+clock(q), previewStep, turnStep, Running)
	}
	var v apiOutput
	err = q.Select(columns, args...).Take(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apiOutput{}, ErrDenied
	}
	return v, err
}
