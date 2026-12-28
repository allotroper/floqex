package harness

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/harness/wakeup"
	"github.com/allotroper/floqex/api/app/services/mcp"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errNoWork = errors.New("no due step")

type lease struct {
	step          model.Step
	run           model.Run
	operation     model.Operation
	offeredMCP    []mcp.Binding
	offeredFiles  map[string]bool
	finalText     string
	finalThinking string
}

// clock_timestamp advances even while waiting for a row lock in a transaction.
func clock(db *gorm.DB) string {
	switch db.Dialector.Name() {
	case "postgres":
		return "CAST(EXTRACT(EPOCH FROM clock_timestamp()) * 1000 AS BIGINT)"
	case "mysql":
		return "CAST(UNIX_TIMESTAMP(NOW(3)) * 1000 AS SIGNED)"
	default:
		return "CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)"
	}
}

func one(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrLeaseLost
	}
	return nil
}

func advance(tx *gorm.DB, run *model.Run, stepID, status, kind string) error {
	err := one(tx.Model(&model.Run{}).Where("id = ? AND revision = ?", run.ID, run.Revision).
		Updates(map[string]any{"status": status, "revision": run.Revision + 1, "error_code": run.ErrorCode}))
	if err != nil {
		return err
	}
	run.Status = status
	run.Revision++
	return event(tx, *run, stepID, kind)
}

func (s *Service) claim(ctx context.Context, owner string, ttl time.Duration, n wakeup.Notice) (*lease, error) {
	l := &lease{}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		step := &l.step
		// Lock the parent run before mutating any steps. Siblings may execute
		// concurrently, but accepting results, commands and claims is serialized.
		query := tx.Model(&model.Step{}).Select("harness_steps.*").
			Joins("JOIN harness_runs AS r ON r.id=harness_steps.run_id").
			Where("r.status IN ?", []string{Queued, Running}).
			Where("((SELECT COUNT(*) FROM harness_steps AS busy WHERE busy.run_id=r.id AND busy.status=? AND busy.lease_until > "+clock(tx)+") < 5)", Running).
			Where("(harness_steps.status = ? OR (harness_steps.status = ? AND lease_until <= "+clock(tx)+"))", Queued, Running)
		if n.ID != "" {
			query = query.Where("harness_steps.id = ? AND harness_steps.run_id = ? AND EXISTS (SELECT 1 FROM harness_outbox WHERE id = ? AND run_id = ? AND step_id = ?)", n.StepID, n.RunID, n.ID, n.RunID, n.StepID)
		}
		if tx.Dialector.Name() == "postgres" {
			query = query.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "r"}, Options: "SKIP LOCKED"})
		}
		if err := query.Order("CASE WHEN harness_steps.status = 'running' THEN 0 ELSE 1 END, lease_until, harness_steps.id").Take(step).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errNoWork
			}
			return err
		}
		if err := tx.Where("id = ?", step.RunID).Take(&l.run).Error; err != nil {
			return err
		}
		if err := one(tx.Model(&model.Step{}).
			Where("id = ? AND status = ? AND lease_epoch = ? AND lease_until <= "+clock(tx), step.ID, step.Status, step.LeaseEpoch).
			Updates(map[string]any{"status": Running, "lease_owner": owner, "lease_epoch": step.LeaseEpoch + 1, "public_text": "", "public_thinking": "",
				"lease_until": gorm.Expr(clock(tx)+" + ?", ttl.Milliseconds())})); err != nil {
			return err
		}
		if step.LeaseEpoch > 0 {
			if step.Status == Running {
				if err := one(tx.Model(&model.Attempt{}).Where("step_id = ? AND epoch = ? AND status = ?", step.ID, step.LeaseEpoch, Running).
					Update("status", "expired")); err != nil {
					return err
				}
			}
			if err := tx.Where("step_id = ?", step.ID).Take(&l.operation).Error; err != nil {
				return err
			}
		} else {
			l.operation = model.Operation{ID: snowflake.GetStringID(), StepID: step.ID, Status: Running}
			if err := tx.Create(&l.operation).Error; err != nil {
				return err
			}
		}
		step.LeaseEpoch++
		step.LeaseOwner = owner
		if err := tx.Create(&model.Attempt{StepID: step.ID, Epoch: step.LeaseEpoch, Owner: owner, Status: Running}).Error; err != nil {
			return err
		}
		return advance(tx, &l.run, step.ID, Running, "step.claimed")
	})
	if err != nil {
		return nil, err
	}
	return l, nil
}

func (l *lease) owned(tx *gorm.DB) *gorm.DB {
	return tx.Model(&model.Step{}).
		Where("id = ? AND lease_owner = ? AND lease_epoch = ? AND status = ? AND lease_until > "+clock(tx),
			l.step.ID, l.step.LeaseOwner, l.step.LeaseEpoch, Running)
}

func (l *lease) checkCommit(tx *gorm.DB) error {
	var step model.Step
	err := l.owned(tx).Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).Take(&step).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrLeaseLost
	}
	if err != nil {
		return err
	}
	return authorize(tx, l.run.Scope)
}

func (s *Service) renew(ctx context.Context, l *lease, ttl time.Duration) error {
	db := s.db.WithContext(ctx)
	if err := authorizeRun(db, l.run); err != nil {
		return err
	}
	return one(l.owned(db).Update("lease_until", gorm.Expr(clock(db)+" + ?", ttl.Milliseconds())))
}

func (s *Service) finish(ctx context.Context, l *lease, status string, output json.RawMessage) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		step := l.step
		if l.run.Origin != "" {
			code := l.run.ErrorCode
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", step.RunID).Take(&l.run).Error; err != nil {
				return err
			}
			if l.run.Status != Running && l.run.Status != Queued {
				return ErrLeaseLost
			}
			l.run.ErrorCode = code
		}
		// Fence the entire transaction before persisting any result or scheduling the next step.
		var text, thinking string
		if status == Succeeded {
			text, thinking = l.finalText, l.finalThinking
		}
		if err := one(l.owned(tx).Updates(map[string]any{
			"status": status, "lease_until": 0, "lease_owner": "",
			"public_text": text, "public_thinking": thinking,
		})); err != nil {
			return err
		}
		if status == Succeeded {
			if err := authorizeRun(tx, l.run); err != nil {
				return err
			}
		}
		if status == Succeeded && step.Kind == createDraft && l.run.Origin != "" {
			if err := saveAgentDraft(tx, l.run, step); err != nil {
				if !errors.Is(err, errAction) && !errors.Is(err, ErrDenied) && !errors.Is(err, ErrCheckpoint) {
					return err
				}
				status, output, l.run.ErrorCode = Failed, nil, errorCode(err)
				if err := one(tx.Model(&model.Step{}).Where("id=?", step.ID).Update("status", Failed)); err != nil {
					return err
				}
			}
		}
		if err := one(tx.Model(&model.Attempt{}).Where("step_id = ? AND epoch = ? AND status = ?", step.ID, step.LeaseEpoch, Running).
			Update("status", status)); err != nil {
			return err
		}
		if err := one(tx.Model(&model.Operation{}).Where("id = ? AND step_id = ? AND status = ?", l.operation.ID, step.ID, Running).
			Updates(map[string]any{"status": status, "receipt": string(output)})); err != nil {
			return err
		}
		if status == Succeeded {
			if err := tx.Create(&model.Checkpoint{RunID: step.RunID, Revision: l.run.Revision + 1,
				SchemaVersion: 1, StepID: step.ID, OperationID: l.operation.ID}).Error; err != nil {
				return err
			}
		}
		if (step.Kind == mcpStep || step.Kind == runScript) && l.run.Origin != "" {
			if err := completeInvocation(tx, l, status); err != nil {
				return err
			}
		}
		if l.run.Origin != "" {
			return settleAgent(tx, l, status, output)
		}
		if status != Succeeded {
			return advance(tx, &l.run, step.ID, status, "run."+status)
		}
		var next model.Step
		err := tx.Where("run_id = ? AND position = ?", step.RunID, step.Position+1).Take(&next).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return advance(tx, &l.run, step.ID, Succeeded, "run.succeeded")
		}
		if err != nil {
			return err
		}
		if err := one(tx.Model(&model.Step{}).Where("id = ? AND status = ?", next.ID, "blocked").Update("status", Queued)); err != nil {
			return err
		}
		if err := enqueue(tx, next); err != nil {
			return err
		}
		return advance(tx, &l.run, step.ID, Queued, "step.succeeded")
	})
}
