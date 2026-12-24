package external

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	model "github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/harness"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Use the caller's values before applying defaults or generating IDs. Marshal
// sorts object keys, and parseInputs preserves numeric literals and nil vs {}.
func workflowDigest(in Request, inputs map[string]any) (string, error) {
	raw, err := json.Marshal(struct {
		Query, ConversationID string
		Inputs                map[string]any
		Attachments           attachments.Inputs `json:"attachments,omitempty"`
	}{in.Query, in.ConversationID, inputs, in.Attachments})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw)), nil
}

func lookupWorkflowRequest(db *gorm.DB, req model.WorkflowRequest) (model.WorkflowRequest, error) {
	var old model.WorkflowRequest
	err := db.Where("workspace_id=? AND key_id=? AND app_id=? AND request_id=?",
		req.WorkspaceID, req.KeyID, req.AppID, req.RequestID).Take(&old).Error
	if err == nil && old.Digest != req.Digest {
		return model.WorkflowRequest{}, harness.ErrConflict
	}
	return old, err
}

// The unique insert fences concurrent submitters across API instances.
// For async runs the receipt and the queue entry must commit together.
// Never hold the transaction open while executing or waiting for the graph.
func submitWorkflow(db *gorm.DB, req *model.WorkflowRequest, in Request) (bool, error) {
	if req.RequestID == "" && !req.Async && len(in.Attachments) == 0 {
		return true, nil
	}
	var created bool
	err := db.Transaction(func(tx *gorm.DB) error {
		created = true
		if req.RequestID != "" {
			result := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "workspace_id"}, {Name: "key_id"}, {Name: "app_id"}, {Name: "request_id"}},
				DoNothing: true,
			}).Create(req)
			if result.Error != nil {
				return result.Error
			}
			created = result.RowsAffected == 1
		}
		if !created {
			return nil
		}
		if len(in.Attachments) > 0 {
			if err := attachments.Bind(tx, workflowRun(req), in.Attachments); err != nil {
				return err
			}
		}
		if req.Async {
			return enqueueWorkflow(tx, req, in)
		}
		return nil
	})
	return created, err
}

func finishWorkflowRequest(ctx context.Context, db *gorm.DB, runID string, out Answer, runErr error) error {
	status, answer := harness.Succeeded, out.Answer
	if runErr != nil {
		status, answer = harness.Failed, ""
		if errors.Is(runErr, context.DeadlineExceeded) {
			status = "timeout"
		}
	}
	// Even a disconnected caller may already have caused external effects.
	// Store a terminal failure instead of releasing the ID for another attempt.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	result := db.WithContext(finish).Model(&model.WorkflowRequest{}).
		Where("run_id=? AND status=?", runID, harness.Running).
		Updates(map[string]any{"status": status, "answer": answer})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrRun
	}
	return nil
}

func replayWorkflow(ctx context.Context, db *gorm.DB, req model.WorkflowRequest, stream Stream) (Answer, error) {
	out := Answer{RunID: req.RunID, ConversationID: req.ConversationID, Async: req.Async}
	if req.Async {
		// Submission permission never grants access to a finished async answer.
		var job model.WorkflowRun
		err := db.Select("status").Where("id=? AND workspace_id=? AND key_id=? AND app_id=?",
			req.RunID, req.WorkspaceID, req.KeyID, req.AppID).Take(&job).Error
		if err != nil {
			return Answer{}, err
		}
		out.Status = job.Status
		return out, nil
	}
	if req.Stream && stream != nil {
		if err := stream.Start(req.RunID, req.ConversationID); err != nil {
			return Answer{}, err
		}
	}
	if req.Status == harness.Running {
		if err := waitForWorkflow(ctx, db, &req); err != nil {
			return Answer{}, err
		}
	}
	switch req.Status {
	case "timeout":
		return Answer{}, context.DeadlineExceeded
	case harness.Succeeded:
		if req.Answer == "" {
			return Answer{}, ErrRun
		}
	default:
		return Answer{}, ErrRun
	}
	// A key may have been revoked during the wait.
	p, err := apikey.AuthorizeRun(db, req.KeyID, req.WorkspaceID, req.AppID)
	if err != nil {
		return Answer{}, err
	}
	if p.AppMode != core_app.AppModeWorkflow {
		return Answer{}, apikey.ErrDenied
	}
	out.Status, out.Answer = req.Status, req.Answer
	if req.Stream && stream != nil {
		// Only the committed public answer is retained, never intermediate output.
		if err := stream.Delta(out.Answer); err != nil {
			return Answer{}, err
		}
	}
	return out, nil
}

func waitForWorkflow(ctx context.Context, db *gorm.DB, req *model.WorkflowRequest) error {
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for req.Status == harness.Running {
		// A lost API process cannot resume an inline graph safely. Fence a late
		// completion just like the worker does for abandoned async jobs.
		if time.Since(req.CreatedAt) > RunTimeout+time.Minute {
			if err := db.Model(&model.WorkflowRequest{}).Where("run_id=? AND status=?", req.RunID, harness.Running).
				Update("status", harness.Failed).Error; err != nil {
				return err
			}
		} else {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-tick.C:
			}
		}
		if err := db.Select("status", "answer").Where("run_id=?", req.RunID).Take(req).Error; err != nil {
			return err
		}
	}
	return nil
}
