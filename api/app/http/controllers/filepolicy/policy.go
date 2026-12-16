package filepolicy

import (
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
	Revision       *int64 `json:"revision"`
	SystemRevision *int64 `json:"system_revision"`
	Inherit        *bool  `json:"inherit"`
	file_policy.Limits
}

func System(c *gin.Context) {
	settings, err := policy.System(database.DB.WithContext(c.Request.Context()))
	reply(c, settings, err)
}

func SaveSystem(c *gin.Context) {
	var req input
	if c.ShouldBindJSON(&req) != nil || req.Revision == nil || *req.Revision < 1 {
		response.Error(c, policy.ErrInvalid)
		return
	}
	settings, err := policy.SaveSystem(database.DB.WithContext(c.Request.Context()), policy.Settings{
		Revision: *req.Revision, Limits: req.Limits,
	})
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
	case errors.Is(err, policy.ErrInvalid), errors.Is(err, policy.ErrAboveSystem):
		response.Error(c, err)
	default:
		response.Abort500(c, "暂时无法读取或保存文件设置，请稍后重试")
	}
}
