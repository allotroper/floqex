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
	"github.com/allotroper/floqex/api/app/services/external"
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func RegisterAgents(v1 *gin.RouterGroup) {
	agents := v1.Group("/external/agents", noStore)
	agents.GET("", authorized(apikey.ScopeRead, listAgents))
	agents.POST("/:app_id/runs", authorized(apikey.ScopeRun, submit))
	agents.GET("/:app_id/runs/:run_id", authorized(apikey.ScopeRunsRead, result))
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
	apps, err := apikey.PublishedApps(db(c), principal.WorkspaceID, principal.AppIDs)
	if err != nil {
		keyError(c, err)
		return
	}
	response.Data(c, gin.H{"agents": apps})
}

func runError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, harness.ErrDenied), errors.Is(err, cfg.ErrDenied), errors.Is(err, cfg.ErrNotPublished), errors.Is(err, apikey.ErrDenied):
		response.Abort404(c, "智能体或任务不存在，或当前密钥无权访问")
	case errors.Is(err, harness.ErrConflict):
		reject(c, http.StatusConflict, "同一 request_id 已用于其他请求")
	case errors.Is(err, harness.ErrInvalid):
		reject(c, http.StatusUnprocessableEntity, "请检查 query 和 request_id")
	case errors.Is(err, harness.ErrAPIUnsupported):
		reject(c, http.StatusUnprocessableEntity, "当前 Harness 配置需要外部接口不支持的权限")
	case errors.Is(err, cfg.ErrModelUnavailable), errors.Is(err, cfg.ErrSkillDependency), errors.Is(err, cfg.ErrInvalid), errors.Is(err, external.ErrConfiguration):
		reject(c, http.StatusUnprocessableEntity, "请检查已发布的智能体配置和依赖")
	case errors.Is(err, context.DeadlineExceeded):
		reject(c, http.StatusGatewayTimeout, "智能体运行超时")
	case errors.Is(err, external.ErrWorkflow):
		reject(c, http.StatusBadGateway, "工作流执行失败或没有输出")
	default:
		response.Abort500(c, "处理智能体请求失败")
	}
}

func actor(c *gin.Context, p apikey.Principal) model.Scope {
	return model.Scope{WorkspaceID: p.WorkspaceID, AppID: c.Param("app_id"), UserID: p.KeyID}
}

func submit(c *gin.Context, p apikey.Principal) {
	var in struct {
		Query          string `json:"query"`
		RequestID      string `json:"request_id"`
		ConversationID string `json:"conversation_id"`
	}
	if !read(c, &in) {
		return
	}
	if strings.TrimSpace(in.Query) == "" || len(in.Query) > 32<<10 || strings.ContainsRune(in.Query, 0) {
		reject(c, http.StatusUnprocessableEntity, "query 不能为空或超过 32 KiB")
		return
	}
	ctx := c.Request.Context()
	switch p.AppMode {
	case core_app.AppModeWorkflow:
		if in.RequestID != "" || !external.ValidConversation(in.ConversationID) {
			reject(c, http.StatusUnprocessableEntity, "工作流仅接收 query 和可选的数字字符串 conversation_id")
			return
		}
		v, err := external.RunWorkflow(ctx, db(c), p, c.Param("app_id"), in.Query, in.ConversationID)
		if err != nil {
			runError(c, err)
			return
		}
		response.Data(c, v)
	case core_app.AppModeHarness:
		if in.ConversationID != "" {
			reject(c, http.StatusUnprocessableEntity, "Harness 仅接收 query 和可选的 request_id")
			return
		}
		if in.RequestID == "" {
			in.RequestID = uuid.NewString()
		}
		s, err := harness.NewAgentService(db(c), nil)
		if err != nil {
			runError(c, err)
			return
		}
		v, err := s.SubmitAPI(ctx, actor(c, p), in.RequestID, in.Query)
		if err != nil {
			runError(c, err)
			return
		}
		// Even a retry of a completed run needs runs:read to see its answer.
		c.JSON(http.StatusAccepted, gin.H{"status": 0, "message": "", "data": gin.H{"run_id": v.RunID, "status": v.Status}})
	default:
		response.Abort403(c)
	}
}

func result(c *gin.Context, p apikey.Principal) {
	if p.AppMode != core_app.AppModeHarness {
		response.Abort404(c, "只有 Harness 支持查询任务")
		return
	}
	s, err := harness.NewAgentService(db(c), nil)
	if err != nil {
		runError(c, err)
		return
	}
	v, err := s.APIResult(c.Request.Context(), actor(c, p), c.Param("run_id"))
	if err != nil {
		runError(c, err)
		return
	}
	response.Data(c, v)
}
