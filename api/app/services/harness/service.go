// Package harness runs ordered steps independently of the submitting process.
// This is a server-side API. Scope and the tool registry must come from trusted
// application code, never from model output or a decoded request.
package harness

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const (
	Queued              = "queued"
	Running             = "running"
	Succeeded           = "succeeded"
	Failed              = "failed"
	NeedsReconciliation = "needs_reconciliation"
	ReadOnly            = "read"
	ExternalWrite       = "write"
)

var (
	ErrInvalid    = errors.New("harness: invalid submission")
	ErrDenied     = errors.New("harness: access denied")
	ErrConflict   = errors.New("harness: request ID reused with different input")
	ErrCheckpoint = errors.New("harness: invalid or missing checkpoint")
	ErrLeaseLost  = errors.New("harness: lease expired or replaced")
)

type Action struct {
	Kind  string          `json:"kind"`
	Input json.RawMessage `json:"input"`
}

type Call struct {
	Scope              model.Scope
	RunID, OperationID string
	Input              json.RawMessage
	Previous           json.RawMessage
	beforeCommit       func(*gorm.DB) error
}

type Tool struct {
	Effect  string
	Execute func(context.Context, Call) (json.RawMessage, error)
	// Lookup must be read-only. Missing evidence never authorizes another write.
	Lookup func(context.Context, Call) (receipt json.RawMessage, confirmed bool, err error)
}

type Service struct {
	db       *gorm.DB
	tools    map[string]Tool
	generate StreamGenerator
}

func New(db *gorm.DB, tools map[string]Tool) (*Service, error) {
	if db == nil || len(tools) == 0 {
		return nil, ErrInvalid
	}
	// The application's SQL logger interpolates bindings, including task input.
	s := &Service{db: db.Session(&gorm.Session{Logger: logger.Discard}), tools: make(map[string]Tool, len(tools))}
	for name, t := range tools {
		if len(name) > 64 || strings.TrimSpace(name) == "" || t.Execute == nil ||
			(t.Effect != ReadOnly && t.Effect != ExternalWrite) {
			return nil, ErrInvalid
		}
		s.tools[name] = t
	}
	return s, nil
}

// Private runs are restricted to the app owner until published app grants
// are resolved. Check the live membership again when claiming and reading.
func authorize(db *gorm.DB, scope model.Scope) error {
	for _, id := range []string{scope.AppID, scope.WorkspaceID, scope.UserID} {
		if v, err := strconv.ParseInt(id, 10, 64); err != nil || v < 1 || strconv.FormatInt(v, 10) != id {
			return ErrDenied
		}
	}
	var n int64
	err := db.Table("core_apps AS a").
		Joins("JOIN workspace_has_users AS m ON m.workspace_id = a.workspace_id AND m.user_id = a.user_id").
		Joins("JOIN users AS u ON u.id = m.user_id").
		Where("a.id = ? AND a.workspace_id = ? AND a.user_id = ? AND u.disabled_at IS NULL AND u.must_change_password = ?", scope.AppID, scope.WorkspaceID, scope.UserID, false).
		Count(&n).Error
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrDenied
	}
	return nil
}

func (s *Service) Submit(ctx context.Context, scope model.Scope, requestID string, actions []Action) (model.Run, error) {
	if strings.TrimSpace(requestID) == "" || len(requestID) > 128 || len(actions) == 0 || len(actions) > 64 {
		return model.Run{}, ErrInvalid
	}
	steps := make([]model.Step, len(actions))
	size := 0
	for i, a := range actions {
		tool, ok := s.tools[a.Kind]
		size += len(a.Input)
		if !ok || size > 4<<20 || !json.Valid(a.Input) {
			return model.Run{}, ErrInvalid
		}
		canonical, err := json.Marshal(a.Input)
		if err != nil {
			return model.Run{}, ErrInvalid
		}
		steps[i] = model.Step{Position: i, Kind: a.Kind, Input: string(canonical), Effect: tool.Effect, Status: "blocked"}
	}
	raw, err := json.Marshal(actions)
	if err != nil {
		return model.Run{}, ErrInvalid
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	run := model.Run{Scope: scope, RequestID: requestID, Digest: digest, Status: Queued, Revision: 1}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := authorize(tx, scope); err != nil {
			return err
		}
		run.ID = snowflake.GetStringID()
		insert := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "workspace_id"}, {Name: "user_id"}, {Name: "app_id"}, {Name: "request_id"}}, DoNothing: true}).Create(&run)
		if insert.Error != nil {
			return insert.Error
		}
		if insert.RowsAffected == 0 {
			run = model.Run{}
			if err := tx.Where("workspace_id = ? AND user_id = ? AND app_id = ? AND request_id = ?", scope.WorkspaceID, scope.UserID, scope.AppID, requestID).Take(&run).Error; err != nil {
				return err
			}
			if run.Digest != digest {
				return ErrConflict
			}
			return nil
		}
		for i := range steps {
			steps[i].ID = snowflake.GetStringID()
			steps[i].RunID = run.ID
		}
		steps[0].Status = Queued
		if err := tx.Create(&steps).Error; err != nil {
			return err
		}
		if err := enqueue(tx, steps[0]); err != nil {
			return err
		}
		return event(tx, run, steps[0].ID, "run.submitted")
	})
	if err != nil {
		return model.Run{}, err
	}
	return run, nil
}

func enqueue(tx *gorm.DB, step model.Step) error {
	return tx.Create(&model.Outbox{ID: snowflake.GetStringID(), StepID: step.ID, RunID: step.RunID}).Error
}

func event(tx *gorm.DB, run model.Run, stepID, kind string) error {
	return tx.Create(&model.Event{RunID: run.ID, Seq: run.Revision, StepID: stepID, Type: kind, Status: run.Status, ErrorCode: run.ErrorCode}).Error
}

func (s *Service) Run(ctx context.Context, scope model.Scope, id string) (model.Run, error) {
	db := s.db.WithContext(ctx)
	if !validID(id) || !validID(scope.WorkspaceID) || !validID(scope.AppID) || !validID(scope.UserID) {
		return model.Run{}, ErrDenied
	}
	var r model.Run
	err := db.Where("id = ? AND workspace_id = ? AND app_id = ? AND user_id = ? AND origin <> ?", id, scope.WorkspaceID, scope.AppID, scope.UserID, model.OriginAPI).Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Run{}, ErrDenied
	}
	if err == nil {
		err = authorizeRun(db, r)
	}
	if err != nil {
		return model.Run{}, err
	}
	return r, nil
}

func (s *Service) Events(ctx context.Context, scope model.Scope, id string, after int64) ([]model.Event, error) {
	if _, err := s.Run(ctx, scope, id); err != nil {
		return nil, err
	}
	var events []model.Event
	err := s.db.WithContext(ctx).Where("run_id = ? AND seq > ?", id, after).Order("seq").Limit(200).Find(&events).Error
	return events, err
}

func receipt(tx *gorm.DB, runID string, position int) (json.RawMessage, error) {
	var op model.Operation
	err := tx.Table("harness_operations AS o").Select("o.*").
		Joins("JOIN harness_steps AS s ON s.id = o.step_id").
		Joins("JOIN harness_checkpoints AS c ON c.step_id = s.id AND c.operation_id = o.id").
		Where("s.run_id = ? AND c.run_id = ? AND s.position = ? AND o.status = ? AND c.schema_version = 1", runID, runID, position, Succeeded).
		Take(&op).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCheckpoint
	}
	if err != nil {
		return nil, err
	}
	if !json.Valid([]byte(op.Receipt)) {
		return nil, ErrCheckpoint
	}
	return json.RawMessage(op.Receipt), nil
}

func (s *Service) Result(ctx context.Context, scope model.Scope, id string, position int) (json.RawMessage, error) {
	if _, err := s.Run(ctx, scope, id); err != nil {
		return nil, err
	}
	return receipt(s.db.WithContext(ctx), id, position)
}
