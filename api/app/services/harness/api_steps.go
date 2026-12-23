package harness

import (
	"context"
	"errors"
	"time"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// An API reader sees the same public step fields as the plaza, without
// exposing a user's question, task assignments, grant data or command IDs.
type apiSnapshot struct {
	Origin         string `json:"origin"`
	Revision       int64  `json:"revision"`
	PreviewsHidden bool   `json:"previews_hidden,omitempty"`
	APIResult
}

func (v RunView) apiResult() APIResult {
	out := APIResult{RunID: v.RunID, ConversationID: v.ConversationID, IncludeSteps: v.IncludeSteps,
		Status: v.Status, Answer: v.Answer, ErrorCode: v.ErrorCode}
	if v.IncludeSteps != nil && *v.IncludeSteps {
		out.Steps = make([]StepContent, len(v.Steps))
		for i, step := range v.Steps {
			out.Steps[i] = step.StepContent
		}
	}
	return out
}

// The key, not its issuer, owns the session. Read the configuration and
// steps only on structural changes, under the same run lock as the plaza.
func (s *Service) apiChanges(ctx context.Context, scope model.Scope, v *RunView) (deltas []StepDelta, refresh bool, err error) {
	q, err := s.apiRunQuery(ctx, scope, v.RunID)
	if err != nil {
		return nil, false, err
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var r model.Run
		row := tx.Table("harness_runs").Where("id IN (?)", q.Select("r.id")).
			Clauses(clause.Locking{Strength: "SHARE"}).Take(&r)
		if errors.Is(row.Error, gorm.ErrRecordNotFound) {
			return ErrDenied
		}
		if row.Error != nil {
			return row.Error
		}
		if v.Revision != 0 {
			deltas, refresh, err = v.changes(tx, r)
			if err != nil || !refresh {
				return err
			}
		}
		refresh = true
		return v.load(tx, r)
	})
	return
}

func (s *Service) watchAPISteps(ctx context.Context, scope model.Scope, id string, authorize apiGrant, emit func(RunEvent) error) (APIResult, error) {
	db := s.db.WithContext(ctx)
	tick := time.NewTicker(120 * time.Millisecond)
	defer tick.Stop()
	v := RunView{RunID: id}
	completed := make(map[int]bool)
	send := func(event RunEvent) error {
		if _, err := apiAccess(db, scope, authorize); err != nil {
			return err
		}
		return emit(event)
	}
	checked := time.Now()
	for {
		deltas, refresh, err := s.apiChanges(ctx, scope, &v)
		if err != nil {
			return APIResult{}, err
		}
		if refresh {
			snap := apiSnapshot{Origin: v.Origin, Revision: v.Revision, PreviewsHidden: v.PreviewsHidden, APIResult: v.apiResult()}
			if err := send(RunEvent{RunID: id, Type: "run.snapshot", Data: snap}); err != nil {
				return APIResult{}, err
			}
			for _, event := range v.CompletedSteps(completed) {
				if err := send(event); err != nil {
					return APIResult{}, err
				}
			}
		}
		for _, d := range deltas {
			if err := send(v.ApplyDelta(d)); err != nil {
				return APIResult{}, err
			}
		}
		done := !v.InFlight()
		if done || time.Since(checked) >= time.Second {
			if _, err := apiAccess(db, scope, authorize); err != nil {
				return APIResult{}, err
			}
			checked = time.Now()
		}
		if done {
			// The final snapshot already delivered all steps, including any
			// bytes committed since the last tick. Don't repeat them at EOF.
			out := v.apiResult()
			out.Steps = nil
			return s.completeAPIResult(ctx, scope, out)
		}
		select {
		case <-ctx.Done():
			return APIResult{}, ctx.Err()
		case <-tick.C:
		}
	}
}

func (s *Service) completeAPIResult(ctx context.Context, scope model.Scope, out APIResult) (APIResult, error) {
	if err := out.loadMCPError(s.db.WithContext(ctx), scope); err != nil {
		return APIResult{}, err
	}
	return s.withApprovals(ctx, scope, out)
}
