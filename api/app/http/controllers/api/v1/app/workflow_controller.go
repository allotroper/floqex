package app

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	appRequest "github.com/allotroper/floqex/api/app/http/requests/api/v1/app"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_workflow"
	appService "github.com/allotroper/floqex/api/app/services/app"
	svc "github.com/allotroper/floqex/api/app/services/workflow"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/google/uuid"

	"github.com/gin-gonic/gin"
)

type WorkflowController struct {
	controllers.BaseController
}

func (con *WorkflowController) Show(c *gin.Context) {
	request := appRequest.GetAppWorkflowRequest{}
	if ok := requests.Validate(c, &request, appRequest.GetAppWorkflow); !ok {
		return
	}

	app, err := appService.GetApp(request.WorkspaceId, request.AppId)
	if err != nil {
		response.Error(c, err)
		return
	}

	if app.ID == "" {
		response.Error(c, exceptions.ErrAppNotFound)
		return
	}

	appWorkflow, err := svc.GetAppWorkflow(app)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Data(c, appWorkflow)
}

func (con *WorkflowController) Store(c *gin.Context) {
	request := appRequest.SaveAppWorkflowRequest{}
	if ok := requests.Validate(c, &request, appRequest.SaveAppWorkflow); !ok {
		return
	}

	app, err := appService.GetApp(request.WorkspaceID, request.AppID)
	if err != nil {
		response.Error(c, err)
		return
	}

	if app.ID == "" {
		response.Error(c, exceptions.ErrAppNotFound)
		return
	}

	appWorkflow, err := svc.SaveAppWorkflow(app, request.Graph)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Data(c, appWorkflow, "保存成功")
}

func (con *WorkflowController) Update(c *gin.Context) {

}

func (con *WorkflowController) Destroy(c *gin.Context) {

}

func (con *WorkflowController) Run(c *gin.Context) {
	request := appRequest.RunAppWorkflowRequest{}
	if ok := requests.Validate(c, &request, appRequest.RunAppWorkflow); !ok {
		return
	}

	app, err := appService.GetApp(request.WorkspaceID, request.AppID)
	if err != nil {
		response.Error(c, err)
		return
	}

	if app.ID == "" {
		response.Error(c, exceptions.ErrAppNotFound)
		return
	}

	appWorkflow, err := svc.GetAppWorkflow(app)
	if err != nil {
		response.Error(c, err)
		return
	}
	startInputs, err := workflow.ParseRunInputs(request.Inputs)
	if err != nil {
		response.Error(c, err)
		return
	}
	workflow.FillEmptyStartConversationID(startInputs)

	graphToRun, err := appWorkflow.GraphData.Clone()
	if err != nil {
		response.Error(c, err)
		return
	}
	if graphToRun == nil {
		response.Error(c, fmt.Errorf("workflow graph is nil"))
		return
	}
	runCtx := buildRunContext(c, app)
	assignedCtx := workflow.AssignGraphRunContext(graphToRun, runCtx)
	assigned := workflow.AssignStartNodeInputs(graphToRun, startInputs)
	logger.DebugString("RunAppWorkflow", "start_inputs_assigned", fmt.Sprintf("count=%d", assigned))
	logger.DebugString("RunAppWorkflow", "run_context_assigned", fmt.Sprintf("count=%d", assignedCtx))
	logger.DebugJSON("RunAppWorkflow", "start_inputs", startInputs)

	runID := uuid.NewString()
	runStreamWorkflow(c, appWorkflow, graphToRun, runID)
}

func (con *WorkflowController) StopRun(c *gin.Context) {
	request := appRequest.StopAppWorkflowRequest{}
	if ok := requests.Validate(c, &request, appRequest.StopAppWorkflow); !ok {
		return
	}

	app, err := appService.GetApp(request.WorkspaceID, request.AppID)
	if err != nil {
		response.Error(c, err)
		return
	}
	if app.ID == "" {
		response.Error(c, exceptions.ErrAppNotFound)
		return
	}

	if ok := svc.CancelRun(request.RunID); !ok {
		response.Error(c, fmt.Errorf("workflow run not found or already finished"))
		return
	}
	response.Data(c, gin.H{
		"run_id": request.RunID,
	}, "已结束运行")
}

func runStreamWorkflow(c *gin.Context, appWorkflow core_app_workflow.CoreAppWorkflow, graphToRun *workflow.Graph, runID string) {
	response.SetEventStreamHeaders(c)

	streamChan := make(chan any, 100)
	moduleName := "runStreamWorkflow"

	runOption := workflow.RunOption{
		Workers:            1,
		PerNodeTimeout:     30 * time.Second,
		CancelOnFirstError: true,
		RunID:              runID,
		WorkflowID:         appWorkflow.ID,
	}
	logger.DebugJSON(moduleName, "run_option", runOption)
	if graphToRun != nil {
		logger.DebugString(moduleName, "graph_stats", fmt.Sprintf("nodes=%d edges=%d", len(graphToRun.Nodes), len(graphToRun.Edges)))
	} else {
		logger.WarnString(moduleName, "graph_stats", "graph_data is nil")
	}

	go func() {
		logger.DebugString(moduleName, "status", "workflow execution started")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		svc.RegisterRunCancel(runID, cancel)
		defer svc.UnregisterRunCancel(runID)
		go func() {
			<-c.Request.Context().Done()
			cancel()
		}()
		result := workflow.RunGraph(ctx, *graphToRun, runOption, streamChan)
		logger.DebugString(moduleName, "status", "workflow execution finished")
		logger.DebugString(moduleName, "summary", fmt.Sprintf("result_nodes=%d has_error=%t", len(result.ByNode), result.Err != nil))
		for nodeID, nodeResult := range result.ByNode {
			logger.DebugJSON(moduleName, "node_result", map[string]any{
				"node_id": nodeID,
				"status":  nodeResult.Status,
				"error":   nodeResult.Error,
				"inputs":  nodeResult.Inputs,
				"outputs": nodeResult.Outputs,
			})
		}
		if result.Err != nil && ctx.Err() == nil {
			go func() {
				defer func() {
					if r := recover(); r != nil {
						return
					}
				}()
				select {
				case streamChan <- map[string]any{"error": result.Err.Error()}:
					logger.ErrorString(moduleName, "error", fmt.Sprintf("Error running workflow: %v", result.Err))
				default:
				}
			}()
		}
	}()

	c.Stream(func(w io.Writer) bool {
		data, ok := <-streamChan
		if !ok {
			logger.DebugString(moduleName, "stream", "channel closed")
			return false
		}
		response.StreamData(c, data)
		return true
	})
}

func buildRunContext(c *gin.Context, app core_app.CoreApp) workflow.RunContext {
	return workflow.RunContext{
		WorkspaceID: app.WorkspaceId,
		AppID:       app.ID,
		UserID:      auth.CurrentUID(c),
	}
}
