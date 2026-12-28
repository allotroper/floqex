package plaza

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/models/plaza_chat_conversation"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/workflowruntime"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"gorm.io/gorm"
)

func LoadWorkflowGraphFromRelease(release core_app_release.CoreAppRelease) (*workflow.Graph, error) {
	return workflowruntime.LoadGraph(release)
}

func ParseAndMergeWorkflowStartInputs(inputs json.RawMessage, query string) (*base.Inputs, error) {
	startInputs, err := workflow.ParseRunInputs(inputs)
	if err != nil {
		return nil, err
	}
	return workflow.UpsertInput(startInputs, "text", query), nil
}

func BindWorkflowGraphInputs(graph *workflow.Graph, startInputs *base.Inputs, rc workflow.RunContext) (inputsAssigned, contextAssigned int) {
	if graph == nil {
		return 0, 0
	}
	inputsAssigned = workflow.AssignStartNodeInputs(graph, startInputs)
	contextAssigned = workflow.AssignGraphRunContext(graph, rc)
	return inputsAssigned, contextAssigned
}

func RunWorkflowGraph(ctx context.Context, graph workflow.Graph, opt workflow.RunOption, streamChan chan<- any) workflow.RunResult {
	return workflow.RunGraph(ctx, graph, opt, streamChan)
}

type ReleasedWorkflowRunParams struct {
	Context        context.Context
	Attachments    attachments.Inputs
	UserID         string
	Query          string
	ConversationID string
	Inputs         json.RawMessage
}

type ReleasedWorkflowRunState struct {
	ImageRun            attachments.Run
	Graph               *workflow.Graph
	PlazaConv           *plaza_chat_conversation.PlazaChatConversation
	RunOption           workflow.RunOption
	QueryTrimmed        string
	StartInputsAssigned int
	RunContextAssigned  int
}

func PrepareReleasedWorkflowForStream(
	release core_app_release.CoreAppRelease,
	runID string,
	p ReleasedWorkflowRunParams,
) (*ReleasedWorkflowRunState, error) {
	graph, err := LoadWorkflowGraphFromRelease(release)
	if err != nil {
		return nil, err
	}
	ctx := p.Context
	if ctx == nil {
		ctx = database.DB.Statement.Context
	}
	db := database.DB.WithContext(ctx)
	if err := graph.PrepareSkills(db, release.WorkspaceId, p.UserID); err != nil {
		return nil, err
	}
	queryTrimmed := strings.TrimSpace(p.Query)
	startInputs, err := ParseAndMergeWorkflowStartInputs(p.Inputs, queryTrimmed)
	if err != nil {
		return nil, err
	}
	if err = workflowruntime.CheckTurnInputs(graph, startInputs, len(p.Attachments) > 0); err != nil {
		return nil, err
	}
	var conv *plaza_chat_conversation.PlazaChatConversation
	var imageRun attachments.Run
	if len(p.Attachments) > 0 {
		imageRun = attachments.Run{Scope: attachments.Scope{WorkspaceID: release.WorkspaceId, AppID: release.AppId, ActorID: p.UserID, Origin: "plaza"}, ID: runID, Kind: "workflow"}
		if release.VersionID != nil {
			imageRun.VersionID = *release.VersionID
		}
		if p.Attachments.HasImages() && !workflowruntime.AcceptsImages(graph) {
			return nil, workflowruntime.InputError("该工作流未配置图片输入")
		}
		if p.Attachments.HasFiles() && !workflowruntime.AcceptsFiles(graph) {
			return nil, workflowruntime.InputError("该工作流未配置文件输入")
		}
		p.Attachments, err = attachments.Prepare(ctx, db, imageRun.Scope, "", "", p.Attachments)
		if err != nil {
			return nil, err
		}
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		var e error
		conv, e = prepareConversation(tx, release.WorkspaceId, release.AppId, release.ID, p.UserID, p.ConversationID, p.Query, p.Inputs, startInputs, p.Attachments)
		if e != nil {
			return e
		}
		if len(p.Attachments) == 0 {
			if err := workflowruntime.BindImages(tx, graph, release.WorkspaceId, nil); err != nil {
				return err
			}
			return workflowruntime.BindFiles(graph, nil)
		}
		imageRun.ConversationID = conv.ID
		var images *attachments.ImageAccess
		if p.Attachments.HasImages() {
			images = attachments.NewImageAccess(db, imageRun, "")
		}
		if err := workflowruntime.BindImageAccess(tx, graph, release.WorkspaceId, images); err != nil {
			return err
		}
		var files *attachments.FileAccess
		if p.Attachments.HasFiles() {
			files = workflowruntime.FileLoader(db, imageRun, "")
		}
		if err := workflowruntime.BindFiles(graph, files); err != nil {
			return err
		}
		return attachments.Bind(tx, imageRun, p.Attachments)
	})
	if err != nil {
		return nil, err
	}
	workflow.FillEmptyStartConversationID(startInputs)
	rc := workflow.RunContext{
		WorkspaceID: release.WorkspaceId,
		AppID:       release.AppId,
		UserID:      p.UserID,
	}
	ia, ca := BindWorkflowGraphInputs(graph, startInputs, rc)
	opt := workflow.RunOption{
		Workers:            1,
		PerNodeTimeout:     30 * time.Second,
		CancelOnFirstError: true,
		RunID:              runID,
		WorkflowID:         release.AppId,
	}
	return &ReleasedWorkflowRunState{
		ImageRun: imageRun, Graph: graph,
		PlazaConv:           conv,
		RunOption:           opt,
		QueryTrimmed:        queryTrimmed,
		StartInputsAssigned: ia,
		RunContextAssigned:  ca,
	}, nil
}
