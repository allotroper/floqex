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
	"github.com/allotroper/floqex/api/app/services/attachments"
	svc "github.com/allotroper/floqex/api/app/services/workflow"
	"github.com/allotroper/floqex/api/app/services/workflowruntime"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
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

	appWorkflow, err := svc.SaveAppWorkflow(app, auth.CurrentUID(c), request.Graph)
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
	if request.Attachments.HasDocuments() {
		c.AbortWithStatusJSON(422, gin.H{"status": 1, "message": "文档附件仅支持广场对话"})
		return
	}
	if err := workflowruntime.CheckTurnInputs(graphToRun, startInputs, len(request.Attachments) > 0); err != nil {
		response.Error(c, err)
		return
	}
	runCtx := buildRunContext(c, app)
	if err := graphToRun.PrepareSkills(database.DB.WithContext(c.Request.Context()), runCtx.WorkspaceID, runCtx.UserID); err != nil {
		response.Error(c, err)
		return
	}
	assignedCtx := workflow.AssignGraphRunContext(graphToRun, runCtx)
	assigned := workflow.AssignStartNodeInputs(graphToRun, startInputs)
	logger.DebugString("RunAppWorkflow", "start_inputs_assigned", fmt.Sprintf("count=%d", assigned))
	logger.DebugString("RunAppWorkflow", "run_context_assigned", fmt.Sprintf("count=%d", assignedCtx))

	runID := uuid.NewString()
	db := database.DB.WithContext(c.Request.Context())
	var imageRun attachments.Run
	var loader llm.ImageLoader
	if len(request.Attachments) > 0 {
		imageRun = attachments.Run{Scope: attachments.Scope{WorkspaceID: runCtx.WorkspaceID, AppID: runCtx.AppID, ActorID: runCtx.UserID, Origin: "debug"}, Kind: "workflow", ID: runID}
		loader = workflowruntime.ImageLoader(db, imageRun, "")
	}
	if err = workflowruntime.BindImages(db, graphToRun, runCtx.WorkspaceID, loader); err != nil {
		response.Error(c, err)
		return
	}
	if loader != nil {
		files, e := attachments.Prepare(c.Request.Context(), db, imageRun.Scope, "", "", request.Attachments)
		if e == nil {
			e = db.Transaction(func(tx *gorm.DB) error { return attachments.Bind(tx, imageRun, files) })
		}
		if e != nil {
			code := attachments.Status(e)
			if code == 500 {
				response.Abort500(c, "图片受理失败")
				return
			}
			c.AbortWithStatusJSON(code, gin.H{"status": 1, "message": e.Error()})
			return
		}
	}
	runStreamWorkflow(c, appWorkflow, graphToRun, runID, imageRun)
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

func runStreamWorkflow(c *gin.Context, appWorkflow core_app_workflow.CoreAppWorkflow, graphToRun *workflow.Graph, runID string, imageRun attachments.Run) {
	response.SetEventStreamHeaders(c)

	streamChan := make(chan any, 100)
	moduleName := "runStreamWorkflow"

	runOption := workflow.RunOption{
		Workers:              1,
		PerNodeTimeout:       30 * time.Second,
		CancelOnFirstError:   true,
		EmitOutputNodeEvents: true,
		RunID:                runID,
		WorkflowID:           appWorkflow.ID,
	}
	logger.DebugJSON(moduleName, "run_option", runOption)
	if graphToRun != nil {
		logger.DebugString(moduleName, "graph_stats", fmt.Sprintf("nodes=%d edges=%d", len(graphToRun.Nodes), len(graphToRun.Edges)))
	} else {
		logger.WarnString(moduleName, "graph_stats", "graph_data is nil")
	}

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		logger.DebugString(moduleName, "status", "workflow execution started")
		if imageRun.ID != "" {
			defer attachments.KeepAlive(ctx, database.DB, imageRun)()
		}
		svc.RegisterRunCancel(runID, cancel)
		defer svc.UnregisterRunCancel(runID)
		result := workflow.RunGraph(ctx, *graphToRun, runOption, streamChan)
		logger.DebugString(moduleName, "status", "workflow execution finished")
		logger.DebugString(moduleName, "summary", fmt.Sprintf("result_nodes=%d has_error=%t", len(result.ByNode), result.Err != nil))
	}()

	c.Stream(func(w io.Writer) bool {
		data, ok := <-streamChan
		if !ok {
			<-finished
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
