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
	plazasvc "github.com/allotroper/floqex/api/app/services/plaza"
	workflowsvc "github.com/allotroper/floqex/api/app/services/workflow"
	"github.com/allotroper/floqex/api/library/auth"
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
	case core_app.AppModeWorkflow:
		runReleasedAppWorkflow(c, request, release)
	default:
		response.Error(c, fmt.Errorf("release mode %q", mode), "该发布类型暂不支持在广场运行")
	}
}

func runReleasedAppWorkflow(c *gin.Context, request plazaRequest.RunReleasedAppRequest, release core_app_release.CoreAppRelease) {
	runID := uuid.NewString()
	state, err := plazasvc.PrepareReleasedWorkflowForStream(release, runID, plazasvc.ReleasedWorkflowRunParams{
		UserID:         auth.CurrentUID(c),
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

	go func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		workflowsvc.RegisterRunCancel(runID, cancel)
		defer workflowsvc.UnregisterRunCancel(runID)
		go func() {
			<-c.Request.Context().Done()
			cancel()
		}()
		result := plazasvc.RunWorkflowGraph(ctx, *state.Graph, state.RunOption, streamChan)
		if result.Err != nil && ctx.Err() == nil {
			func() {
				defer func() {
					if r := recover(); r != nil {
						logger.ErrorString(moduleName, "panic", fmt.Sprintf("send stream error panic recovered: %v", r))
					}
				}()
				select {
				case streamChan <- map[string]any{"error": result.Err.Error()}:
				default:
				}
			}()
		}
		if err := plazasvc.PersistPlazaAfterWorkflowSuccess(state.Graph, result, state.PlazaConv, release.ID, state.QueryTrimmed); err != nil {
			cid := ""
			if state.PlazaConv != nil {
				cid = state.PlazaConv.ID
			}
			logger.WarnString(moduleName, "plaza_chat_persist", fmt.Sprintf("conv=%s err=%v", cid, err))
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
