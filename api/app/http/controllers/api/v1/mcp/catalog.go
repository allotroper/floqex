package mcp

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/allotroper/floqex/api/app/http/response"
	svc "github.com/allotroper/floqex/api/app/services/mcp"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/gin-gonic/gin"
)

// Register requires the authenticated workspace route group.
func Register(group *gin.RouterGroup) {
	g := group.Group("/mcp/connections")
	g.GET("", list)
	g.POST("", save)
	g.PUT("/:connection_id", save)
	g.PUT("/:connection_id/credential", credential)
	g.PUT("/:connection_id/tools/:tool_id", review)
	g.POST("/:connection_id/test", discover("test"))
	g.POST("/:connection_id/preview", discover("preview"))
	g.POST("/:connection_id/sync", discover("sync"))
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
	case errors.Is(err, svc.ErrInvalid):
		code, message = http.StatusUnprocessableEntity, "请检查 MCP 配置、地址白名单和请求参数"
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

func list(c *gin.Context) {
	v, err := svc.List(database.DB.WithContext(c.Request.Context()), c.Param("workspace_id"), auth.CurrentUID(c))
	send(c, v, err)
}

func save(c *gin.Context) {
	var in svc.ConnectionInput
	if !read(c, &in) {
		return
	}
	v, err := svc.Save(c.Request.Context(), database.DB, c.Param("workspace_id"), auth.CurrentUID(c), c.Param("connection_id"), in)
	send(c, v, err)
}

func credential(c *gin.Context) {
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
	v, err := svc.SaveCredential(c.Request.Context(), database.DB, c.Param("workspace_id"), auth.CurrentUID(c), c.Param("connection_id"), in.Revision, *in.Token)
	send(c, v, err)
}

func review(c *gin.Context) {
	var in svc.ReviewInput
	if !read(c, &in) {
		return
	}
	v, err := svc.Review(c.Request.Context(), database.DB, c.Param("workspace_id"), auth.CurrentUID(c), c.Param("connection_id"), c.Param("tool_id"), in)
	send(c, v, err)
}

func discover(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			Revision  int64  `json:"revision"`
			PreviewID string `json:"preview_id,omitempty"`
		}
		if !read(c, &in) {
			return
		}
		ctx, w, u, id := c.Request.Context(), c.Param("workspace_id"), auth.CurrentUID(c), c.Param("connection_id")
		if action == "preview" {
			v, err := svc.PreviewSync(ctx, database.DB, w, u, id, in.Revision)
			send(c, v, err)
			return
		}
		if action == "sync" {
			v, err := svc.Sync(ctx, database.DB, w, u, id, in.Revision, in.PreviewID)
			send(c, v, err)
			return
		}
		count, err := svc.TestConnection(ctx, database.DB, w, u, id, in.Revision)
		send(c, gin.H{"tool_count": count}, err)
	}
}
