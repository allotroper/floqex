package filepolicy

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/models/file_policy"
	policy "github.com/allotroper/floqex/api/app/services/filepolicy"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/gin-gonic/gin"
)

type input struct {
	FileLimits             json.RawMessage `json:"file_limits"`
	ChatImagesEnabled      json.RawMessage `json:"chat_images_enabled"`
	ChatImagesWorkspaces   json.RawMessage `json:"chat_images_workspaces"`
	ChatImageRetentionDays json.RawMessage `json:"chat_image_retention_days"`
	Revision               *int64          `json:"revision"`
	SystemRevision         *int64          `json:"system_revision"`
	Inherit                *bool           `json:"inherit"`
	file_policy.Limits
}

func System(c *gin.Context) {
	settings, err := policy.AdminSettings(database.DB.WithContext(c.Request.Context()))
	reply(c, settings, err)
}

func SaveSystem(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	var req input
	if c.ShouldBindJSON(&req) != nil || req.Revision == nil || *req.Revision < 1 {
		response.Error(c, policy.ErrInvalid)
		return
	}
	var days int
	if req.ChatImageRetentionDays != nil && (json.Unmarshal(req.ChatImageRetentionDays, &days) != nil || !policy.ValidRetention(days)) {
		response.Error(c, policy.ErrRetention)
		return
	}
	settings := policy.Settings{Revision: *req.Revision, Limits: req.Limits, ChatImageRetentionDays: days}
	if req.FileLimits != nil && (json.Unmarshal(req.FileLimits, &settings.FileLimits) != nil || settings.FileLimits == nil || !settings.FileLimits.ValidChat()) {
		response.Error(c, policy.ErrChatLimits)
		return
	}
	if req.ChatImagesEnabled != nil || req.ChatImagesWorkspaces != nil {
		if json.Unmarshal(req.ChatImagesEnabled, &settings.ChatImagesEnabled) != nil || settings.ChatImagesEnabled == nil ||
			json.Unmarshal(req.ChatImagesWorkspaces, &settings.ChatImagesWorkspaces) != nil || settings.ChatImagesWorkspaces == nil {
			response.Error(c, policy.ErrImageAccess)
			return
		}
	}
	settings, err := policy.SaveSystem(database.DB.WithContext(c.Request.Context()), settings)
	reply(c, settings, err)
}

func Workspace(c *gin.Context) {
	settings, err := policy.Workspace(database.DB.WithContext(c.Request.Context()), c.Param("workspace_id"), auth.CurrentUID(c))
	reply(c, settings, err)
}

func SaveWorkspace(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	var req input
	if c.ShouldBindJSON(&req) != nil || req.Revision == nil || *req.Revision < 0 || req.SystemRevision == nil || *req.SystemRevision < 1 || req.Inherit == nil {
		response.Error(c, errors.New("请确认文件设置和版本信息"))
		return
	}
	if req.FileLimits != nil || req.ChatImagesEnabled != nil || req.ChatImagesWorkspaces != nil {
		response.Abort403(c, "仅平台管理员可修改对话附件设置")
		return
	}
	settings, err := policy.SaveWorkspace(database.DB.WithContext(c.Request.Context()), c.Param("workspace_id"), auth.CurrentUID(c), policy.WorkspaceSettings{
		Settings: policy.Settings{Revision: *req.Revision, Limits: req.Limits}, SystemRevision: *req.SystemRevision, Inherit: *req.Inherit,
	})
	reply(c, settings, err)
}

func reply(c *gin.Context, data any, err error) {
	c.Header("Cache-Control", "no-store")
	switch {
	case err == nil:
		response.Data(c, data)
	case errors.Is(err, policy.ErrConflict):
		c.AbortWithStatusJSON(http.StatusConflict, gin.H{"status": 1, "code": "SETTINGS_CONFLICT", "message": err.Error()})
	case errors.Is(err, policy.ErrForbidden):
		response.Abort403(c)
	case errors.Is(err, policy.ErrChatLimits), errors.Is(err, policy.ErrImageAccess), errors.Is(err, policy.ErrImageScope), errors.Is(err, policy.ErrRetention), errors.Is(err, policy.ErrInvalid), errors.Is(err, policy.ErrAboveSystem):
		response.Error(c, err)
	default:
		response.Abort500(c, "暂时无法读取或保存文件设置，请稍后重试")
	}
}
