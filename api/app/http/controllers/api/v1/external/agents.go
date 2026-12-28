package external

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/models/core_app"
	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/external"
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/gin-gonic/gin"
)

func RegisterAgents(v1 *gin.RouterGroup) {
	agents := v1.Group("/external/agents", noStore)
	agents.GET("", authorized(apikey.ScopeRead, listAgents))
	agents.POST("/:app_id/runs", authorized(apikey.ScopeRun, submit))
	agents.POST("/:app_id/files", authorized(apikey.ScopeRun, uploadFile))
	agents.POST("/:app_id/files/check-upload", authorized(apikey.ScopeRun, checkFile))
	agents.GET("/:app_id/runs/:run_id", authorized(apikey.ScopeRunsRead, result))
	agents.POST("/:app_id/runs/:run_id/approvals/:approval_id", authorized(apikey.ScopeRunsApprove, decide))
}

func authorized(scope string, next func(*gin.Context, apikey.Principal)) gin.HandlerFunc {
	return func(c *gin.Context) {
		headers := c.Request.Header.Values("Authorization")
		if len(headers) != 1 {
			keyError(c, apikey.ErrUnauthorized)
			return
		}
		scheme, token, ok := strings.Cut(headers[0], " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") {
			keyError(c, apikey.ErrUnauthorized)
			return
		}
		principal, err := apikey.Authenticate(db(c), token, scope, c.Param("app_id"))
		if err != nil {
			keyError(c, err)
			return
		}
		next(c, principal)
	}
}

func listAgents(c *gin.Context, principal apikey.Principal) {
	ids := principal.AppIDs
	if principal.AllApps {
		ids = nil // Only an explicit grant may request the entire published catalog.
	} else if len(ids) == 0 {
		keyError(c, apikey.ErrDenied)
		return
	}
	apps, err := external.PublishedAgents(db(c), principal.WorkspaceID, ids)
	if err != nil {
		keyError(c, err)
		return
	}
	response.Data(c, gin.H{"agents": apps})
}

func runError(c *gin.Context, err error) {
	if code := attachments.Status(err); code != 500 {
		c.AbortWithStatusJSON(code, gin.H{"status": 1, "message": err.Error()})
		return
	}
	if input, ok := errors.AsType[external.InputError](err); ok {
		reject(c, http.StatusUnprocessableEntity, input.Error())
		return
	}
	switch {
	case errors.Is(err, harness.ErrDenied), errors.Is(err, cfg.ErrDenied), errors.Is(err, cfg.ErrNotPublished), errors.Is(err, apikey.ErrDenied):
		response.Abort404(c, "智能体、会话或任务不存在，或当前密钥无权访问")
	case errors.Is(err, harness.ErrConversationBusy):
		reject(c, http.StatusConflict, "当前会话上一轮尚未结束，请在结束后再继续对话")
	case errors.Is(err, harness.ErrConflict):
		reject(c, http.StatusConflict, "同一 request_id 已用于其他请求")
	case errors.Is(err, harness.ErrInvalid):
		reject(c, http.StatusUnprocessableEntity, "请检查 query 和 request_id")
	case errors.Is(err, harness.ErrAPIPersonalMCP):
		reject(c, http.StatusUnprocessableEntity, "已发布的 Agent 使用个人 MCP 凭据，请改用服务账号连接后重新发布")
	case errors.Is(err, harness.ErrAPISkillDrafts):
		reject(c, http.StatusUnprocessableEntity, "外部 API 不支持创建个人技能草稿，请关闭角色的技能草稿权限后重新发布")
	case errors.Is(err, harness.ErrAPISkillScript):
		reject(c, http.StatusUnprocessableEntity, "外部 API 不支持运行技能脚本，请改用不含脚本的技能后重新发布")
	case errors.Is(err, harness.ErrAPIUnsupported):
		reject(c, http.StatusUnprocessableEntity, "当前 Agent 配置需要外部接口不支持的权限")
	case errors.Is(err, cfg.ErrMCPUnavailable):
		reject(c, http.StatusUnprocessableEntity, cfg.ErrMCPUnavailable.Error())
	case errors.Is(err, cfg.ErrModelUnavailable), errors.Is(err, cfg.ErrSkillDependency), errors.Is(err, cfg.ErrInvalid), errors.Is(err, external.ErrConfiguration):
		reject(c, http.StatusUnprocessableEntity, "请检查已发布的智能体配置和依赖")
	case errors.Is(err, context.DeadlineExceeded):
		reject(c, http.StatusGatewayTimeout, "智能体运行超时")
	case errors.Is(err, external.ErrRun):
		reject(c, http.StatusBadGateway, "智能体执行失败或没有输出")
	default:
		response.Abort500(c, "处理智能体请求失败")
	}
}

func actor(c *gin.Context, p apikey.Principal) model.Scope {
	return model.Scope{WorkspaceID: p.WorkspaceID, AppID: c.Param("app_id"), UserID: p.KeyID}
}

func submit(c *gin.Context, p apikey.Principal) {
	var in external.Request
	if !read(c, &in) {
		return
	}
	stream := newRunStream(c)
	defer stream.close()
	answer, err := external.Run(stream.ctx, db(c), p, c.Param("app_id"), in, stream)
	if c.Request.Context().Err() != nil {
		return
	}
	if stream.runID != "" {
		stream.finish(answer, err)
	} else if errors.Is(err, external.ErrRun) && answer.APIMCPError != nil {
		c.AbortWithStatusJSON(http.StatusBadGateway, gin.H{"status": 1, "message": "MCP 工具调用异常", "data": answer})
	} else if errors.Is(err, external.ErrRun) && len(answer.Steps) > 0 {
		c.AbortWithStatusJSON(http.StatusBadGateway, gin.H{"status": 1, "message": "智能体执行失败或没有输出", "data": answer})
	} else if err != nil {
		runError(c, err)
	} else if answer.Async || answer.Status == harness.WaitingApproval {
		c.JSON(http.StatusAccepted, gin.H{"status": 0, "message": "", "data": answer})
	} else {
		response.Data(c, answer)
	}
}

func result(c *gin.Context, p apikey.Principal) {
	if p.AppMode == core_app.AppModeWorkflow {
		v, err := external.WorkflowResult(db(c), p, c.Param("app_id"), c.Param("run_id"))
		if err != nil {
			runError(c, err)
			return
		}
		response.Data(c, v)
		return
	}
	s, err := harness.NewAgentService(db(c), nil)
	if err != nil {
		runError(c, err)
		return
	}
	if resumeStream(c, p, s, apikey.ScopeRunsRead) {
		return
	}
	v, err := s.APIResult(c.Request.Context(), actor(c, p), c.Param("run_id"))
	if err != nil {
		runError(c, err)
		return
	}
	response.Data(c, v)
}
