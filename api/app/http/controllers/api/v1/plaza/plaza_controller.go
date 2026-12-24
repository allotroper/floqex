package plaza

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	appRequest "github.com/allotroper/floqex/api/app/http/requests/api/v1/app"
	plazaRequest "github.com/allotroper/floqex/api/app/http/requests/api/v1/plaza"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/services/attachments"
	plazasvc "github.com/allotroper/floqex/api/app/services/plaza"
	workflowsvc "github.com/allotroper/floqex/api/app/services/workflow"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/spf13/cast"
)

type PlazaController struct {
	controllers.BaseController
}

func (con *PlazaController) ShowConversations(c *gin.Context) {
	request := plazaRequest.ListPlazaConversationsRequest{}
	if ok := requests.Validate(c, &request, plazaRequest.ListPlazaConversations); !ok {
		return
	}

	rows, pager, err := plazasvc.ListPlazaConversations(c, request.WorkspaceId, request.AppId, auth.CurrentUID(c))
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Data(c, gin.H{"conversations": rows, "pager": pager})
}

func (con *PlazaController) ShowConversation(c *gin.Context) {
	request := plazaRequest.GetPlazaConversationRequest{}
	if ok := requests.Validate(c, &request, plazaRequest.GetPlazaConversation); !ok {
		return
	}

	perPage := cast.ToInt(c.Query("per_page"))
	beforeID := strings.TrimSpace(c.Query("before_id"))
	conv, msgs, hasMore, err := plazasvc.GetPlazaConversationMessages(
		request.WorkspaceId, request.AppId, request.ConversationId, auth.CurrentUID(c), beforeID, perPage,
	)
	if err != nil {
		switch {
		case errors.Is(err, plazasvc.ErrConversationNotFound):
			response.Abort404(c, "会话不存在")
		case errors.Is(err, plazasvc.ErrConversationForbidden):
			response.Abort403(c, "无权访问该会话")
		default:
			response.Error(c, err)
		}
		return
	}

	response.Data(c, gin.H{"conversation": conv, "messages": msgs, "has_more": hasMore})
}

func (con *PlazaController) ShowReleasedApps(c *gin.Context) {
	request := appRequest.GetAppPageRequest{}
	if ok := requests.Validate(c, &request, appRequest.GetAppPage); !ok {
		return
	}

	rows, err := plazasvc.ListReleasedApps(request.WorkspaceId)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Data(c, gin.H{"apps": rows})
}

func (con *PlazaController) RunReleasedApp(c *gin.Context) {
	request := plazaRequest.RunReleasedAppRequest{}
	if ok := requests.Validate(c, &request, plazaRequest.RunReleasedApp); !ok {
		return
	}

	release, err := plazasvc.GetWorkspaceRelease(request.WorkspaceId, request.AppId)
	if err != nil {
		if errors.Is(err, plazasvc.ErrReleaseNotFound) {
			response.Abort404(c, "应用尚未发布")
			return
		}
		response.Error(c, err)
		return
	}

	mode := strings.TrimSpace(release.Mode)
	if mode == "" {
		mode = core_app.AppModeWorkflow
	}
	switch mode {
	case core_app.AppModeHarness:
		response.Error(c, errors.New("请通过智能体任务接口运行已发布的 Agent"))
	case core_app.AppModeWorkflow:
		runReleasedAppWorkflow(c, request, release)
	default:
		response.Error(c, fmt.Errorf("release mode %q", mode), "该发布类型暂不支持在广场运行")
	}
}

func runReleasedAppWorkflow(c *gin.Context, request plazaRequest.RunReleasedAppRequest, release core_app_release.CoreAppRelease) {
	runID := uuid.NewString()
	state, err := plazasvc.PrepareReleasedWorkflowForStream(release, runID, plazasvc.ReleasedWorkflowRunParams{
		Context: c.Request.Context(), Attachments: request.Attachments, UserID: auth.CurrentUID(c),
		Query:          request.Query,
		ConversationID: request.ConversationID,
		Inputs:         request.Inputs,
	})
	if err != nil {
		handlePlazaWorkflowPrepareError(c, err)
		return
	}

	streamReleasedWorkflow(c, release, state)
}

func handlePlazaWorkflowPrepareError(c *gin.Context, err error) {
	switch {
	case attachments.Status(err) != 500:
		c.AbortWithStatusJSON(attachments.Status(err), gin.H{"status": 1, "message": err.Error()})
	case errors.Is(err, plazasvc.ErrConversationNotFound):
		response.Abort404(c, "会话不存在")
	case errors.Is(err, plazasvc.ErrConversationForbidden):
		response.Abort403(c, "无权访问该会话")
	default:
		response.Error(c, err, "准备运行失败")
	}
}

func streamReleasedWorkflow(c *gin.Context, release core_app_release.CoreAppRelease, state *plazasvc.ReleasedWorkflowRunState) {
	response.SetEventStreamHeaders(c)

	streamChan := make(chan any, 100)
	moduleName := "streamReleasedWorkflow"
	runID := state.RunOption.RunID

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	finished := make(chan struct{})
	var persistFailed bool
	go func() {
		defer close(finished)
		if state.ImageRun.ID != "" {
			defer attachments.KeepAlive(ctx, database.DB, state.ImageRun)()
		}
		workflowsvc.RegisterRunCancel(runID, cancel)
		defer workflowsvc.UnregisterRunCancel(runID)
		result := plazasvc.RunWorkflowGraph(ctx, *state.Graph, state.RunOption, streamChan)
		if err := plazasvc.PersistPlazaAfterWorkflowSuccess(state.Graph, result, state.PlazaConv, release.ID, state.QueryTrimmed, state.ImageRun); err != nil {
			persistFailed = true
			logger.WarnString(moduleName, "plaza_chat_persist", "failed to save conversation turn")
		}
	}()

	// Clients stop reading at workflow_finished. Hold that frame and the
	// trailing message_end until both messages and their links are committed.
	var terminal []any
	c.Stream(func(w io.Writer) bool {
		data, ok := <-streamChan
		if !ok {
			<-finished
			if persistFailed {
				response.StreamData(c, gin.H{"event": "workflow_finished", "data": gin.H{"id": runID, "workflow_id": release.AppId, "status": "failed", "error": "回答已生成，但会话保存失败。请先核对运行结果，避免重复执行。"}})
			} else {
				for _, frame := range terminal {
					response.StreamData(c, frame)
				}
			}
			return false
		}
		event, _ := data.(map[string]any)
		if len(terminal) > 0 || event["event"] == "workflow_finished" {
			terminal = append(terminal, data)
		} else {
			response.StreamData(c, data)
		}
		return true
	})
}
