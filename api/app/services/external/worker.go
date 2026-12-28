package external

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	model "github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/harness"
	"github.com/allotroper/floqex/api/app/services/workflowruntime"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const RunTimeout = 5 * time.Minute

// ServeWorkflows uses a separate execution slot in the existing worker. The
// durable queue is the database, so no delivery depends on the HTTP client.
func ServeWorkflows(ctx context.Context, db *gorm.DB) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		worked, err := ProcessWorkflow(ctx, db)
		if err != nil && ctx.Err() == nil {
			slog.Warn("API workflow queue operation failed")
		}
		if worked && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// ProcessWorkflow claims at most one job. Never retry a started graph after
// a crash: it may already have written memory or performed an external action.
func ProcessWorkflow(ctx context.Context, db *gorm.DB) (bool, error) {
	db = db.Session(&gorm.Session{Logger: logger.Discard})
	q := db.WithContext(ctx)
	if err := q.Model(&model.WorkflowRun{}).
		Where("status=? AND started_at < ?", harness.Running, time.Now().Add(-RunTimeout-time.Minute)).
		Updates(map[string]any{"status": harness.Failed, "error_code": "interrupted", "payload": ""}).Error; err != nil {
		return false, err
	}
	var job model.WorkflowRun
	err := q.Transaction(func(tx *gorm.DB) error {
		next := tx.Where("status=?", harness.Queued).Order("id")
		if tx.Dialector.Name() == "postgres" {
			next = next.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
		}
		if err := next.Take(&job).Error; err != nil {
			return err
		}
		claim := tx.Model(&model.WorkflowRun{}).Where("id=? AND status=?", job.ID, harness.Queued).
			Updates(map[string]any{"status": harness.Running, "started_at": time.Now()})
		if claim.Error == nil && claim.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return claim.Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	work, cancel := context.WithTimeout(ctx, RunTimeout)
	defer cancel()
	answer, err := processSubmitted(work, db.WithContext(work), job)
	status, code := harness.Succeeded, ""
	if err != nil {
		status = harness.Failed
		switch {
		case errors.Is(work.Err(), context.DeadlineExceeded):
			code = "timeout"
		case errors.Is(work.Err(), context.Canceled):
			code = "interrupted"
		case errors.Is(err, apikey.ErrDenied):
			code = "authorization_revoked"
		default:
			code = "run_failed"
		}
		answer = ""
	}
	// Even a shutdown should persist a terminal state when the DB is available.
	finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	save := db.WithContext(finish).Model(&model.WorkflowRun{}).Where("id=? AND status=?", job.ID, harness.Running).
		Updates(map[string]any{"status": status, "payload": "", "answer": answer, "error_code": code})
	if save.Error == nil && save.RowsAffected != 1 {
		return true, ErrRun
	}
	return true, save.Error
}

func processSubmitted(ctx context.Context, db *gorm.DB, job model.WorkflowRun) (string, error) {
	p, err := apikey.AuthorizeRun(db, job.KeyID, job.WorkspaceID, job.AppID)
	if err != nil {
		return "", err
	}
	if p.AppMode != core_app.AppModeWorkflow {
		return "", apikey.ErrDenied
	}
	var version core_app_release.Version
	err = db.Where("id=? AND workspace_id=? AND app_id=? AND mode=?", job.VersionID, job.WorkspaceID, job.AppID, p.AppMode).Take(&version).Error
	if err != nil {
		return "", err
	}
	var in Request
	var wrapped attachmentJob
	if json.Unmarshal([]byte(job.Payload), &wrapped) != nil {
		return "", ErrConfiguration
	}
	switch {
	case wrapped.Files != nil && wrapped.Images != nil:
		return "", ErrConfiguration
	case wrapped.Files != nil:
		in = *wrapped.Files
		if !in.Attachments.HasFiles() {
			return "", ErrConfiguration
		}
	case wrapped.Images != nil:
		in = *wrapped.Images
		if !in.Attachments.HasImages() || in.Attachments.HasFiles() {
			return "", ErrConfiguration
		}
	default:
		if json.Unmarshal([]byte(job.Payload), &in) != nil || len(in.Attachments) > 0 {
			return "", ErrConfiguration
		}
	}
	if in.ConversationID != job.ConversationID {
		return "", ErrConfiguration
	}
	snapshot := json.RawMessage(version.Snapshot)
	release := core_app_release.CoreAppRelease{WorkspaceId: job.WorkspaceID, AppId: job.AppID, OverrideConfigs: &snapshot}
	inputs, err := parseInputs(in.Inputs)
	if err != nil {
		return "", ErrConfiguration
	}
	graph, start, err := prepareWorkflow(db, p, release, in, inputs)
	if err != nil || !start.Async {
		return "", ErrConfiguration
	}
	if len(in.Attachments) > 0 {
		run := workflowRun(&model.WorkflowRequest{WorkspaceID: job.WorkspaceID, AppID: job.AppID, KeyID: job.KeyID, RunID: job.ID, ConversationID: job.ConversationID, VersionID: &job.VersionID, Async: true})
		if err = workflowruntime.BindTurnAttachments(db, graph, run, in.Attachments); err != nil {
			return "", err
		}
	}
	out, err := executeWorkflow(ctx, graph, job.AppID, job.ID, job.ConversationID, nil)
	if err != nil {
		return "", err
	}
	if _, err := apikey.AuthorizeRun(db, job.KeyID, job.WorkspaceID, job.AppID); err != nil {
		return "", err
	}
	return out.Answer, nil
}
