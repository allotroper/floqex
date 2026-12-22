package skills

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/http/controllers/admin"
	"github.com/allotroper/floqex/api/app/http/response"
	svc "github.com/allotroper/floqex/api/app/services/skills"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/gin-gonic/gin"
)

type library func(*gin.Context) svc.Library

func Register(group *gin.RouterGroup) {
	g := group.Group("/skills")
	h := library(func(c *gin.Context) svc.Library {
		return svc.MemberLibrary(database.DB.WithContext(c.Request.Context()), c.Param("workspace_id"), auth.CurrentUID(c))
	})
	h.register(g)
	g.POST("", h.create)
	g.GET("/:id/references", references)
	g.POST("/:id/submit", submit)
}

// RegisterAdmin must be mounted after site authentication, password and
// setup checks. Workspace handlers cannot select this library by URL or body.
func RegisterAdmin(group *gin.RouterGroup) {
	registerAdmin(group, func(c *gin.Context) svc.Library {
		return svc.SystemLibrary(database.DB.WithContext(c.Request.Context()))
	})
}

// RegisterWorkspaceAdmin requires the authenticated workspace management group.
func RegisterWorkspaceAdmin(group *gin.RouterGroup) {
	registerAdmin(group, func(c *gin.Context) svc.Library {
		return svc.WorkspaceAdminLibrary(database.DB.WithContext(c.Request.Context()), c.Param("workspace_id"))
	})
}

func registerAdmin(group *gin.RouterGroup, h library) {
	g := group.Group("/skills", func(c *gin.Context) {
		if admin.CurrentID(c) == "" {
			send(c, nil, svc.ErrDenied)
		}
	})
	h.register(g)
	g.POST("", func(c *gin.Context) {
		var in svc.Content
		if !read(c, &in) {
			return
		}
		out, err := h(c).Create("", in)
		send(c, out, err)
	})
}

func (h library) register(g *gin.RouterGroup) {
	g.GET("", h.list)
	g.GET("/:id", h.get)
	g.POST("/import", h.upload)
	g.PUT("/:id", h.save)
	g.POST("/:id/publish", h.publish)
	g.PUT("/:id/enabled", h.enable)
	g.DELETE("/:id", h.archive)
}

func send(c *gin.Context, data any, err error) {
	c.Header("Cache-Control", "no-store")
	var code int
	var msg string
	switch {
	case err == nil:
		response.Data(c, data)
		return
	case errors.Is(err, svc.ErrDenied):
		code, msg = http.StatusForbidden, "无权访问此技能，或技能已停用"
	case errors.Is(err, svc.ErrRequiredTool):
		code, msg = http.StatusUnprocessableEntity, "请刷新页面，检查技能依赖的 MCP 工具是否已启用且允许调用"
	case errors.Is(err, svc.ErrUnsupportedMetadata):
		code, msg = http.StatusUnprocessableEntity, "此技能声明了暂不支持的工具、依赖或元数据，请检查 SKILL.md 文件头"
	case errors.Is(err, svc.ErrInvalid):
		code, msg = http.StatusUnprocessableEntity, "请检查技能名称、描述、正文、附件格式和版本信息"
	case errors.Is(err, svc.ErrConflict):
		code, msg = http.StatusConflict, "技能已更新，请刷新后重试"
	case errors.Is(err, svc.ErrStorage):
		code, msg = http.StatusServiceUnavailable, "无法读取或校验技能内容，请联系管理员检查私有对象存储"
	default:
		code, msg = http.StatusInternalServerError, "处理技能请求失败"
	}
	c.AbortWithStatusJSON(code, gin.H{"status": 1, "message": msg})
}

func read(c *gin.Context, dst any) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err != nil || !utf8.Valid(raw) || d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		send(c, nil, svc.ErrInvalid)
		return false
	}
	return true
}

func (h library) list(c *gin.Context) {
	out, err := h(c).List()
	send(c, out, err)
}

func (h library) get(c *gin.Context) {
	out, err := h(c).Get(c.Param("id"))
	send(c, out, err)
}

func references(c *gin.Context) {
	out, err := svc.References(database.DB.WithContext(c.Request.Context()), c.Param("workspace_id"), auth.CurrentUID(c), c.Param("id"))
	send(c, out, err)
}

func (h library) create(c *gin.Context) {
	var in struct {
		Scope string `json:"scope"`
		svc.Content
	}
	if !read(c, &in) {
		return
	}
	out, err := h(c).Create(in.Scope, in.Content)
	send(c, out, err)
}

func (h library) save(c *gin.Context) {
	var in struct {
		Revision int64 `json:"revision"`
		svc.Content
	}
	if !read(c, &in) {
		return
	}
	if in.Files == nil {
		send(c, nil, svc.ErrInvalid)
		return
	}
	out, err := h(c).Save(c.Param("id"), in.Revision, in.Content)
	send(c, out, err)
}

func (h library) publish(c *gin.Context) {
	var in struct {
		Revision int64 `json:"revision"`
	}
	if !read(c, &in) {
		return
	}
	out, err := h(c).Publish(c.Param("id"), in.Revision)
	send(c, out, err)
}

func submit(c *gin.Context) {
	var in struct {
		Revision int64 `json:"revision"`
	}
	if !read(c, &in) {
		return
	}
	out, err := svc.Submit(database.DB.WithContext(c.Request.Context()), c.Param("workspace_id"), auth.CurrentUID(c), c.Param("id"), in.Revision)
	send(c, out, err)
}

func (h library) enable(c *gin.Context) {
	var in struct {
		Revision int64 `json:"revision"`
		Enabled  *bool `json:"enabled"`
	}
	if !read(c, &in) {
		return
	}
	if in.Enabled == nil {
		send(c, nil, svc.ErrInvalid)
		return
	}
	out, err := h(c).SetEnabled(c.Param("id"), in.Revision, *in.Enabled)
	send(c, out, err)
}

func (h library) archive(c *gin.Context) {
	revision, err := strconv.ParseInt(c.Query("revision"), 10, 64)
	if err != nil {
		send(c, nil, svc.ErrInvalid)
		return
	}
	out, err := h(c).Archive(c.Param("id"), revision)
	send(c, out, err)
}

func (h library) upload(c *gin.Context) {
	// Stream into a bounded buffer. MultipartForm may spool larger parts to disk.
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, svc.MaxImportBytes+8192)
	reader, err := c.Request.MultipartReader()
	if err != nil {
		send(c, nil, svc.ErrInvalid)
		return
	}
	var scope, filename string
	var data []byte
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			send(c, nil, svc.ErrInvalid)
			return
		}
		switch part.FormName() {
		case "scope":
			raw, err := io.ReadAll(io.LimitReader(part, 17))
			if scope != "" || part.FileName() != "" || err != nil || len(raw) == 0 || len(raw) > 16 {
				send(c, nil, svc.ErrInvalid)
				return
			}
			scope = string(raw)
		case "file":
			if filename != "" || part.FileName() == "" {
				send(c, nil, svc.ErrInvalid)
				return
			}
			filename = part.FileName()
			data, err = io.ReadAll(io.LimitReader(part, svc.MaxImportBytes+1))
			if err != nil || len(data) > svc.MaxImportBytes {
				send(c, nil, svc.ErrInvalid)
				return
			}
		default:
			send(c, nil, svc.ErrInvalid)
			return
		}
	}
	out, err := h(c).Import(scope, filename, data)
	send(c, out, err)
}
