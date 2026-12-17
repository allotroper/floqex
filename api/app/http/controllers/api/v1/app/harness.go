package app

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/allotroper/floqex/api/app/http/requests"
	appRequest "github.com/allotroper/floqex/api/app/http/requests/api/v1/app"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/gin-gonic/gin"
)

func harnessScope(c *gin.Context) harness.Scope {
	return harness.Scope{AppID: c.Param("app_id"), WorkspaceID: c.Param("workspace_id"), UserID: auth.CurrentUID(c)}
}

func decodeDraft(c *gin.Context, dst any) bool {
	d := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20))
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"status": 1, "message": "请检查智能体配置格式和请求大小"})
		return false
	}
	return true
}

func draftError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, harnessconfig.ErrDenied):
		response.Abort403(c)
	case errors.Is(err, harnessconfig.ErrConflict):
		c.AbortWithStatusJSON(http.StatusConflict, gin.H{"status": 1, "message": harnessconfig.ErrConflict.Error()})
	case errors.Is(err, harnessconfig.ErrInvalid), errors.Is(err, harnessconfig.ErrModelUnavailable), errors.Is(err, harnessconfig.ErrNotPublished):
		response.Error(c, err)
	default:
		response.Abort500(c, "智能体配置操作失败，请稍后重试")
	}
}

func (con *AppController) GetHarnessDraft(c *gin.Context) {
	if !requests.Validate(c, &appRequest.ShowAppRequest{}, appRequest.ShowApp) {
		return
	}
	cfg, err := harnessconfig.Get(database.DB.WithContext(c.Request.Context()), harnessScope(c))
	if err != nil {
		draftError(c, err)
		return
	}
	response.Data(c, cfg)
}

func (con *AppController) SaveHarnessDraft(c *gin.Context) {
	var input harnessconfig.Config
	if !requests.Validate(c, &appRequest.ShowAppRequest{}, appRequest.ShowApp) || !decodeDraft(c, &input) {
		return
	}
	cfg, err := harnessconfig.Save(database.DB.WithContext(c.Request.Context()), harnessScope(c), input)
	if err != nil {
		draftError(c, err)
		return
	}
	response.Updated(c, cfg)
}

func (con *AppController) publishHarness(c *gin.Context) {
	var input struct {
		Revision int64 `json:"draft_revision"`
	}
	if !decodeDraft(c, &input) {
		return
	}
	if input.Revision < 1 {
		draftError(c, harnessconfig.ErrInvalid)
		return
	}
	rel, err := harnessconfig.Publish(database.DB.WithContext(c.Request.Context()), harnessScope(c), input.Revision)
	if err != nil {
		draftError(c, err)
		return
	}
	response.Data(c, rel, "发布成功")
}
