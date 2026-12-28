// Package external runs published workflows without impersonating a Plaza user.
package external

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	model "github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/harness"
	"github.com/allotroper/floqex/api/app/services/workflowruntime"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var ErrConfiguration = workflowruntime.ErrConfiguration

func ValidConversation(id string) bool {
	if id == "" {
		return true
	}
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}

func runWorkflow(ctx context.Context, db *gorm.DB, p apikey.Principal, appID string, in Request, stream Stream) (Answer, error) {
	if p.KeyID == "" || p.AppMode != core_app.AppModeWorkflow || !slices.Contains(p.AppIDs, appID) {
		return Answer{}, apikey.ErrDenied
	}
	db = db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard})
	inputs, err := parseInputs(in.Inputs)
	if err != nil {
		return Answer{}, err
	}
	req := model.WorkflowRequest{WorkspaceID: p.WorkspaceID, KeyID: p.KeyID, AppID: appID, RequestID: in.RequestID}
	if in.RequestID != "" {
		// Check before assigning a conversation or validating against a newer
		// release. The first accepted request owns the execution and its format.
		req.Digest, err = workflowDigest(in, inputs)
		if err != nil {
			return Answer{}, err
		}
		old, err := lookupWorkflowRequest(db, req)
		if err == nil {
			return replayWorkflow(ctx, db, old, stream)
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return Answer{}, err
		}
	}
	var release core_app_release.CoreAppRelease
	err = db.Where("workspace_id=? AND app_id=? AND enabled=? AND mode IN ?", p.WorkspaceID, appID, true, []string{core_app.AppModeWorkflow, ""}).Take(&release).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Answer{}, apikey.ErrDenied
	}
	if err != nil {
		return Answer{}, err
	}
	if in.ConversationID == "" {
		in.ConversationID = snowflake.GetStringID()
	}
	graph, start, err := prepareWorkflow(db, p, release, in, inputs)
	if err != nil {
		return Answer{}, err
	}
	req.VersionID, req.ConversationID = release.VersionID, in.ConversationID
	req.Async, req.Stream = start.Async, start.Stream
	if req.Async {
		req.RunID = snowflake.GetStringID()
	} else {
		req.RunID, req.Status = uuid.NewString(), harness.Running
	}
	run := workflowRun(&req)
	if len(in.Attachments) > 0 {
		if in.Attachments.HasImages() && !start.AcceptsImages {
			return Answer{}, InputError("该工作流没有配置图片输入")
		}
		if in.Attachments.HasFiles() && !start.AcceptsFiles {
			return Answer{}, InputError("该工作流没有配置文件输入")
		}
		if err = workflowruntime.BindTurnAttachments(db, graph, run, in.Attachments); err != nil {
			return Answer{}, err
		}
		in.Attachments, err = attachments.Prepare(ctx, db, run.Scope, req.RequestID, req.Digest, in.Attachments)
		if err != nil {
			return Answer{}, err
		}
	}
	created, err := submitWorkflow(db, &req, in)
	if err != nil {
		return Answer{}, err
	}
	if !created {
		old, err := lookupWorkflowRequest(db, req)
		if err != nil {
			return Answer{}, err
		}
		return replayWorkflow(ctx, db, old, stream)
	}
	if req.Async {
		return Answer{RunID: req.RunID, ConversationID: req.ConversationID, Status: harness.Queued, Async: true}, nil
	}
	if len(in.Attachments) > 0 {
		defer attachments.KeepAlive(ctx, db, run)()
	}
	if !req.Stream {
		stream = nil
	}
	out, err := executeWorkflow(ctx, graph, appID, req.RunID, req.ConversationID, stream)
	if req.RequestID != "" {
		if saveErr := finishWorkflowRequest(ctx, db, req.RunID, out, err); saveErr != nil {
			return Answer{}, saveErr
		}
	}
	return out, err
}

func workflowRun(req *model.WorkflowRequest) attachments.Run {
	kind := "workflow"
	if req.Async {
		kind = "async"
	}
	version := ""
	if req.VersionID != nil {
		version = *req.VersionID
	}
	return attachments.Run{VersionID: version, Scope: attachments.Scope{WorkspaceID: req.WorkspaceID, AppID: req.AppID, ActorID: req.KeyID, Origin: "api"}, ID: req.RunID, Kind: kind, ConversationID: req.ConversationID}
}

func prepareWorkflow(db *gorm.DB, p apikey.Principal, release core_app_release.CoreAppRelease, in Request, values map[string]any) (*workflow.Graph, *workflowruntime.Start, error) {
	return workflowruntime.Prepare(db, release, workflowruntime.Request{
		WorkspaceID: p.WorkspaceID, AppID: release.AppId, UserID: p.KeyID, MemberID: p.UserID,
		Text: in.Query, ConversationID: in.ConversationID, Inputs: values,
	})
}

func executeWorkflow(ctx context.Context, graph *workflow.Graph, appID, runID, conversationID string, stream Stream) (Answer, error) {
	opt := workflowruntime.RunOptions(appID, runID)
	var raw strings.Builder
	var sent string
	var writeErr error
	if stream != nil {
		if err := stream.Start(opt.RunID, conversationID); err != nil {
			return Answer{}, err
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		opt.OnAnswerDelta = func(text string) {
			raw.WriteString(text)
			// Wait for split reasoning tags and trailing whitespace before
			// exposing a prefix that cannot be taken back.
			visible := strings.TrimSpace(harness.PublicText(raw.String(), false))
			if chunk, ok := strings.CutPrefix(visible, sent); ok && chunk != "" {
				if writeErr = stream.Delta(chunk); writeErr != nil {
					cancel()
					return
				}
				sent = visible
			}
		}
	}
	r := workflow.RunGraph(ctx, *graph, opt, nil)
	if writeErr != nil {
		return Answer{}, writeErr
	}
	if ctx.Err() != nil {
		return Answer{}, ctx.Err()
	}
	answer := strings.TrimSpace(harness.PublicText(workflow.AssistantOutputText(*graph, r), true))
	if r.Err != nil || answer == "" {
		return Answer{}, ErrRun
	}
	if stream != nil {
		if tail, ok := strings.CutPrefix(answer, sent); ok && tail != "" {
			if err := stream.Delta(tail); err != nil {
				return Answer{}, err
			}
		}
	}
	return Answer{RunID: opt.RunID, Status: "succeeded", ConversationID: conversationID, Answer: answer}, nil
}
