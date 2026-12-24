// Package external separates workspace sessions from the narrower credentials
// used to invoke published agents.
package external

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/external"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/site"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func RegisterKeys(workspace *gin.RouterGroup) {
	keys := workspace.Group("/api-keys", noStore)
	keys.GET("", overview)
	keys.POST("", create)
	keys.POST("/:key_id/reveal", reveal)
	keys.PUT("/:key_id", update)
	keys.DELETE("/:key_id", revoke)
}

func noStore(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Next()
}

func read(c *gin.Context, dst any) bool {
	d := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10))
	d.DisallowUnknownFields()
	err := d.Decode(dst)
	if code := attachments.Status(err); err != nil && code != 500 {
		c.AbortWithStatusJSON(code, gin.H{"status": 1, "message": err.Error()})
		return false
	}
	if err != nil || d.Decode(new(any)) != io.EOF {
		reject(c, http.StatusBadRequest, "请提供符合接口定义的 JSON 对象，正文上限 128 KiB")
		return false
	}
	return true
}

func reject(c *gin.Context, status int, message string) {
	c.AbortWithStatusJSON(status, gin.H{"status": 1, "message": message})
}

func keyError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, apikey.ErrUnauthorized):
		c.Header("WWW-Authenticate", "Bearer")
		reject(c, http.StatusUnauthorized, "请提供有效的 API Key")
	case errors.Is(err, apikey.ErrDenied):
		response.Abort403(c, "无权访问该接口或资源")
	case errors.Is(err, apikey.ErrInvalid):
		reject(c, http.StatusUnprocessableEntity, "请检查密钥名称、接口权限、智能体授权范围和版本")
	case errors.Is(err, apikey.ErrConflict):
		reject(c, http.StatusConflict, "密钥已被修改，请刷新后重试")
	case errors.Is(err, apikey.ErrNotFound):
		response.Abort404(c, "密钥不存在或已撤销")
	case errors.Is(err, apikey.ErrSecretUnavailable):
		reject(c, http.StatusUnprocessableEntity, "旧密钥未保存可查看的原文，请创建新密钥后替换")
	case errors.Is(err, apikey.ErrSecretStorage):
		reject(c, http.StatusServiceUnavailable, "密钥存储暂不可用，请联系管理员检查配置")
	default:
		response.Abort500(c, "处理 API 授权失败")
	}
}

func db(c *gin.Context) *gorm.DB {
	return database.DB.WithContext(c.Request.Context())
}

func overview(c *gin.Context) {
	conn, ws, uid := db(c), c.Param("workspace_id"), auth.CurrentUID(c)
	canManage, err := apikey.Manageable(conn, ws, uid)
	if err != nil {
		keyError(c, err)
		return
	}
	items := []apikey.View{}
	if canManage {
		items, err = apikey.List(conn, ws, uid)
		if err != nil {
			keyError(c, err)
			return
		}
	}
	apps, err := external.PublishedAgents(conn, ws, nil)
	if err != nil {
		keyError(c, err)
		return
	}
	settings, err := site.Load(conn.Select("server_url", "api_prefix"))
	if err != nil {
		response.Abort500(c, "读取对外 API 地址失败")
		return
	}
	response.Data(c, gin.H{
		"can_manage": canManage, "keys": items, "apps": apps,
		"external_api_base_url": settings.ExternalAPIBaseURL(),
	})
}

func create(c *gin.Context) {
	var in apikey.Input
	if !read(c, &in) {
		return
	}
	key, secret, err := apikey.Create(db(c), c.Param("workspace_id"), auth.CurrentUID(c), in)
	if err != nil {
		keyError(c, err)
		return
	}
	response.Created(c, gin.H{"key": key, "secret": secret})
}

func reveal(c *gin.Context) {
	var in struct {
		Revision int64 `json:"revision"`
	}
	if !read(c, &in) {
		return
	}
	id := c.Param("key_id")
	secret, err := apikey.Reveal(db(c), c.Param("workspace_id"), auth.CurrentUID(c), id, in.Revision)
	if err != nil {
		keyError(c, err)
		return
	}
	response.Data(c, gin.H{"id": id, "revision": in.Revision, "secret": secret})
}

func update(c *gin.Context) {
	var in apikey.Input
	if !read(c, &in) {
		return
	}
	key, err := apikey.Update(db(c), c.Param("workspace_id"), auth.CurrentUID(c), c.Param("key_id"), in)
	if err != nil {
		keyError(c, err)
		return
	}
	response.Data(c, key)
}

func revoke(c *gin.Context) {
	revision, err := strconv.ParseInt(c.Query("revision"), 10, 64)
	if err != nil || revision < 1 {
		keyError(c, apikey.ErrInvalid)
		return
	}
	if err := apikey.Revoke(db(c), c.Param("workspace_id"), auth.CurrentUID(c), c.Param("key_id"), revision); err != nil {
		keyError(c, err)
		return
	}
	response.Success(c)
}
