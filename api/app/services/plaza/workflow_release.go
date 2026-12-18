package plaza

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/models/plaza_chat_conversation"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
)

func LoadWorkflowGraphFromRelease(release core_app_release.CoreAppRelease) (*workflow.Graph, error) {
	if release.OverrideConfigs == nil || len(*release.OverrideConfigs) == 0 {
		return nil, fmt.Errorf("发布配置为空")
	}
	var payload struct {
		Workflow struct {
			WorkflowID string          `json:"workflow_id"`
			Graph      json.RawMessage `json:"graph"`
		} `json:"workflow"`
	}
	if err := json.Unmarshal(*release.OverrideConfigs, &payload); err != nil {
		return nil, err
	}
	if len(payload.Workflow.Graph) == 0 {
		return nil, fmt.Errorf("发布工作流图为空")
	}
	var graph workflow.Graph
	if err := json.Unmarshal(payload.Workflow.Graph, &graph); err != nil {
		return nil, err
	}
	return &graph, nil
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
	UserID         string
	Query          string
	ConversationID string
	Inputs         json.RawMessage
}

type ReleasedWorkflowRunState struct {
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
	if err := graph.PrepareSkills(database.DB, release.WorkspaceId, p.UserID); err != nil {
		return nil, err
	}
	queryTrimmed := strings.TrimSpace(p.Query)
	startInputs, err := ParseAndMergeWorkflowStartInputs(p.Inputs, queryTrimmed)
	if err != nil {
		return nil, err
	}
	conv, err := PreparePlazaConversationForWorkflow(
		release.WorkspaceId,
		release.AppId,
		release.ID,
		p.UserID,
		p.ConversationID,
		p.Query,
		p.Inputs,
		startInputs,
	)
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
		Graph:               graph,
		PlazaConv:           conv,
		RunOption:           opt,
		QueryTrimmed:        queryTrimmed,
		StartInputsAssigned: ia,
		RunContextAssigned:  ca,
	}, nil
}
