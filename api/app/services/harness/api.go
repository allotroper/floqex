package harness

import (
	"context"
	"errors"

	"github.com/allotroper/floqex/api/app/models/core_app"
	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"gorm.io/gorm"
)

var ErrAPIUnsupported = errors.New("harness: published capabilities unavailable to API keys")

type APIResult struct {
	RunID     string `json:"run_id"`
	Status    string `json:"status"`
	Answer    string `json:"answer,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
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

// SubmitAPI accepts a key identity from the authenticated route. Even an
// idempotent replay after completion must not confer permission to read results.
func (s *Service) SubmitAPI(ctx context.Context, scope model.Scope, requestID, query string) (APIResult, error) {
	r, err := s.submitAgent(ctx, scope, model.OriginAPI, Submission{RequestID: requestID, Query: query})
	if err != nil {
		return APIResult{}, err
	}
	return APIResult{RunID: r.ID, Status: r.Status}, nil
}

// APIResult is called after authenticating runs:read. This permission can be
// granted independently of agents:run, so do not use the worker's run guard.
func (s *Service) APIResult(ctx context.Context, scope model.Scope, runID string) (APIResult, error) {
	if !validID(runID) || !validID(scope.UserID) || !validID(scope.AppID) || !validID(scope.WorkspaceID) {
		return APIResult{}, ErrDenied
	}
	var v APIResult
	err := s.db.WithContext(ctx).Table("harness_runs AS r").
		Select("r.id AS run_id, r.status, r.error_code, CASE WHEN r.status = ? THEN s.answer ELSE '' END AS answer", Succeeded).
		Joins("JOIN harness_sessions AS s ON s.run_id = r.id").
		Where("r.origin = ? AND r.workspace_id = ? AND r.app_id = ? AND r.user_id = ? AND r.id = ?", model.OriginAPI, scope.WorkspaceID, scope.AppID, scope.UserID, runID).
		Take(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return APIResult{}, ErrDenied
	}
	return v, err
}
