// Package files exposes the same management actions under two distinct auth chains.
package files

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"unicode"

	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/services/files"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/allotroper/floqex/api/library/storage"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func RegisterAdmin(group *gin.RouterGroup) {
	group.GET("/files/workspaces", workspaces)
	register(group, true)
}

func RegisterWorkspace(group *gin.RouterGroup) {
	register(group, false)
}

type handler func(*gin.Context, files.Manager)

func register(group *gin.RouterGroup, admin bool) {
	// Authority comes from the router, never from an ID in the query or body.
	scoped := func(action handler) gin.HandlerFunc {
		return func(c *gin.Context) {
			c.Header("Cache-Control", "no-store")
			if id := c.Param("id"); id != "" && !snowflake.IsSnowflakeID(id) {
				fileError(c, gorm.ErrRecordNotFound)
				return
			}
			if c.Request.Method == http.MethodPut {
				c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
			}
			db := database.DB.WithContext(c.Request.Context())
			if admin {
				action(c, files.Admin(db))
				return
			}
			manager, err := files.Workspace(db, c.Param("workspace_id"), auth.CurrentUID(c))
			if errors.Is(err, gorm.ErrRecordNotFound) {
				response.Abort403(c)
				return
			}
			if err != nil {
				response.Abort500(c, "无法确认工作空间权限")
				return
			}
			action(c, manager)
		}
	}
	group.GET("/files", scoped(list))
	group.GET("/files/:id/download", scoped(download))
	group.PUT("/files/:id/name", scoped(rename))
	group.PUT("/files/:id/archive", scoped(archive))
}

func workspaces(c *gin.Context) {
	var search files.Search
	if c.ShouldBindQuery(&search) != nil {
		response.ValidationError(c, map[string][]string{"query": {"无效的分页或搜索参数"}})
		return
	}
	items, total, err := files.AdminWorkspaces(database.DB.WithContext(c.Request.Context()), search)
	if err != nil {
		response.Abort500(c, "无法读取工作空间列表")
		return
	}
	response.Data(c, gin.H{"items": items, "total": total})
}

func list(c *gin.Context, manager files.Manager) {
	var filter files.Filter
	if c.ShouldBindQuery(&filter) != nil ||
		(filter.WorkspaceID != "" && !snowflake.IsSnowflakeID(filter.WorkspaceID)) {
		response.ValidationError(c, map[string][]string{"query": {"无效的分页或筛选参数"}})
		return
	}
	page, err := manager.List(filter)
	if err != nil {
		response.Abort500(c, "无法读取文件列表")
		return
	}
	response.Data(c, page)
}

func fileError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		response.Abort404(c, "文件不存在或不可访问")
	case errors.Is(err, files.ErrName):
		response.ValidationError(c, map[string][]string{"name": {files.ErrName.Error()}})
	default:
		response.Abort500(c, "文件操作失败，请稍后重试")
	}
}

func rename(c *gin.Context, manager files.Manager) {
	var input struct {
		Name string `json:"name" binding:"required,max=255"`
	}
	if c.ShouldBindJSON(&input) != nil {
		fileError(c, files.ErrName)
		return
	}
	if err := manager.Rename(c.Param("id"), input.Name); err != nil {
		fileError(c, err)
		return
	}
	response.Success(c)
}

func archive(c *gin.Context, manager files.Manager) {
	var input struct {
		Archived *bool `json:"archived" binding:"required"`
	}
	if c.ShouldBindJSON(&input) != nil {
		response.ValidationError(c, map[string][]string{"archived": {"请指定归档状态"}})
		return
	}
	if err := manager.Archive(c.Param("id"), *input.Archived); err != nil {
		fileError(c, err)
		return
	}
	response.Success(c)
}

func download(c *gin.Context, manager files.Manager) {
	file, err := manager.Original(c.Param("id"))
	if err != nil {
		fileError(c, err)
		return
	}
	reader, err := storage.Open(c.Request.Context(), config.GetString("deepcore.disk_driver"), file.Path)
	if err != nil {
		response.Abort500(c, "无法读取原文件")
		return
	}
	defer reader.Close()
	// The MinIO SDK opens the object lazily. Do not send 200 or attachment
	// headers before verifying that we can read the start of the object.
	first := make([]byte, min(file.FileSize, 32<<10))
	if _, err := io.ReadFull(reader, first); err != nil {
		response.Abort500(c, "无法读取原文件")
		return
	}
	name := path.Base(strings.ReplaceAll(file.Name, "\\", "/"))
	if name == "." || name == ".." || name == "/" || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		name = "download"
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	c.Header("Content-Length", strconv.FormatInt(file.FileSize, 10))
	c.Header("Content-Type", "application/octet-stream")
	c.Status(http.StatusOK)
	if _, err := c.Writer.Write(first); err != nil {
		return
	}
	if _, err := io.CopyN(c.Writer, reader, file.FileSize-int64(len(first))); err != nil {
		// A short body must stay short. Never append a JSON error to an attachment.
		c.Abort()
	}
}
