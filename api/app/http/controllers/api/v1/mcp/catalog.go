package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/allotroper/floqex/api/app/http/controllers/admin"
	"github.com/allotroper/floqex/api/app/http/response"
	svc "github.com/allotroper/floqex/api/app/services/mcp"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/gin-gonic/gin"
)

// Register requires the authenticated workspace route group.
func Register(group *gin.RouterGroup) {
	register(group, memberCatalog)
}

// RegisterAdmin must be mounted after the independent admin login, password
// change and site initialization checks. No workspace URL can enter this path.
func RegisterAdmin(group *gin.RouterGroup) {
	group.GET("/mcp/domain-policy", domainPolicy)
	group.PUT("/mcp/domain-policy", domainPolicy)
	register(group, systemCatalog)
}

// RegisterWorkspaceAdmin is for the site administration routes after their
// login, setup and target workspace checks.
func RegisterWorkspaceAdmin(group *gin.RouterGroup) {
	register(group, workspaceAdminCatalog)
}

type catalogMode int

const (
	memberCatalog catalogMode = iota
	systemCatalog
	workspaceAdminCatalog
)

type action func(*gin.Context, context.Context, string, string)

func register(group *gin.RouterGroup, mode catalogMode) {
	handle := func(next action) gin.HandlerFunc {
		return func(c *gin.Context) {
			ctx := c.Request.Context()
			if mode == memberCatalog {
				next(c, ctx, c.Param("workspace_id"), auth.CurrentUID(c))
				return
			}
			id := admin.CurrentID(c)
			if id == "" {
				send(c, nil, svc.ErrDenied)
				return
			}
			if mode == systemCatalog {
				next(c, svc.WithSystemAdmin(ctx, id), svc.SystemWorkspaceID, id)
				return
			}
			workspace := c.Param("workspace_id")
			next(c, svc.WithWorkspaceAdmin(ctx, workspace, id), workspace, id)
		}
	}
	g := group.Group("/mcp/connections")
	g.GET("", handle(list))
	g.POST("", handle(save))
	g.PUT("/:connection_id", handle(save))
	g.PUT("/:connection_id/credential", handle(credential))
	g.PUT("/:connection_id/tools/:tool_id", handle(review))
	g.POST("/:connection_id/test", handle(discover("test")))
	g.POST("/:connection_id/preview", handle(discover("preview")))
	g.POST("/:connection_id/sync", handle(syncTools))
}

func send(c *gin.Context, data any, err error) {
	c.Header("Cache-Control", "no-store")
	var code int
	var message string
	switch {
	case err == nil:
		response.Data(c, data)
		return
	case errors.Is(err, svc.ErrDenied):
		code, message = http.StatusForbidden, "无权访问此 MCP 服务或工具，或服务已停用"
	case errors.Is(err, svc.ErrAllowlistEmpty):
		code, message = http.StatusServiceUnavailable, "远程 MCP 已禁用。请联系平台管理员在「MCP 工具管理」中配置域名访问。"
	case errors.Is(err, svc.ErrHostNotAllowed):
		code, message = http.StatusUnprocessableEntity, "服务域名不在白名单中。请核对地址，或联系平台管理员在「MCP 工具管理」中添加域名。"
	case errors.Is(err, svc.ErrAuthConfig):
		code, message = http.StatusUnprocessableEntity, "请检查认证方式和请求头名称。更换服务地址、身份或认证方式后，服务账号需重新填写对应凭据。"
	case errors.Is(err, svc.ErrCredentialStorage):
		code, message = http.StatusServiceUnavailable, "无法加密 MCP 凭据，请联系管理员为 API 和 Worker 配置相同的 MCP_CREDENTIAL_KEY。"
	case errors.Is(err, svc.ErrInvalid):
		code, message = http.StatusUnprocessableEntity, "请检查 MCP 服务地址和请求参数"
	case errors.Is(err, svc.ErrCredentialRequired):
		code, message = http.StatusUnprocessableEntity, "请先配置本人的 MCP 凭据"
	case errors.Is(err, svc.ErrConflict):
		code, message = http.StatusConflict, "服务配置或授权已变化，请刷新后重试"
	case errors.Is(err, svc.ErrDisabled):
		code, message = http.StatusServiceUnavailable, "MCP 服务地址或凭据不可用，请联系管理员检查配置"
	case errors.Is(err, svc.ErrUpstream), errors.Is(err, svc.ErrUnavailable):
		code, message = http.StatusBadGateway, "无法获取 MCP 工具，请检查服务、授权和工具定义"
	default:
		code, message = http.StatusInternalServerError, "处理 MCP 请求失败"
	}
	c.AbortWithStatusJSON(code, gin.H{"status": 1, "message": message})
}

func read(c *gin.Context, dst any) bool {
	d := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10))
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		send(c, nil, svc.ErrInvalid)
		return false
	}
	return true
}

func list(c *gin.Context, ctx context.Context, w, u string) {
	v, err := svc.List(database.DB.WithContext(ctx), w, u)
	send(c, v, err)
}

func save(c *gin.Context, ctx context.Context, w, u string) {
	var in svc.ConnectionInput
	if !read(c, &in) {
		return
	}
	v, err := svc.Save(ctx, database.DB, w, u, c.Param("connection_id"), in)
	send(c, v, err)
}

func credential(c *gin.Context, ctx context.Context, w, u string) {
	var in struct {
		Revision int64   `json:"revision"`
		Token    *string `json:"token"`
	}
	if !read(c, &in) {
		return
	}
	if in.Token == nil {
		send(c, nil, svc.ErrInvalid)
		return
	}
	v, err := svc.SaveCredential(ctx, database.DB, w, u, c.Param("connection_id"), in.Revision, *in.Token)
	send(c, v, err)
}

func review(c *gin.Context, ctx context.Context, w, u string) {
	var in svc.ReviewInput
	if !read(c, &in) {
		return
	}
	v, err := svc.Review(ctx, database.DB, w, u, c.Param("connection_id"), c.Param("tool_id"), in)
	send(c, v, err)
}

func syncTools(c *gin.Context, ctx context.Context, w, u string) {
	var in svc.SyncInput
	if !read(c, &in) {
		return
	}
	v, err := svc.SyncWithOptions(ctx, database.DB, w, u, c.Param("connection_id"), in)
	send(c, v, err)
}

func discover(operation string) action {
	return func(c *gin.Context, ctx context.Context, w, u string) {
		var in struct {
			Revision  int64  `json:"revision"`
			PreviewID string `json:"preview_id,omitempty"`
		}
		if !read(c, &in) {
			return
		}
		id := c.Param("connection_id")
		if operation == "preview" {
			v, err := svc.PreviewSync(ctx, database.DB, w, u, id, in.Revision)
			send(c, v, err)
			return
		}
		count, err := svc.TestConnection(ctx, database.DB, w, u, id, in.Revision)
		send(c, gin.H{"tool_count": count}, err)
	}
}
