package mcp

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/allotroper/floqex/api/app/http/controllers/admin"
	"github.com/allotroper/floqex/api/app/http/response"
	svc "github.com/allotroper/floqex/api/app/services/mcp"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/gin-gonic/gin"
)

// A list of 256 full-length domain names with JSON framing exceeds 64 KiB.
const DomainPolicyMaxBytes = 80 << 10

type domainPolicyInput struct {
	revision *int64
	mode     string
	hosts    []string
}

func (in *domainPolicyInput) decode(c *gin.Context) bool {
	d := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, DomainPolicyMaxBytes))
	if start, err := d.Token(); err != nil || start != json.Delim('{') {
		return false
	}
	// Never silently accept a second mode that changes the scope of access.
	fields := map[string]any{"revision": &in.revision, "mode": &in.mode, "hosts": &in.hosts}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || fields[name] == nil || d.Decode(fields[name]) != nil {
			return false
		}
		delete(fields, name)
	}
	end, err := d.Token()
	return err == nil && end == json.Delim('}') && d.Decode(new(any)) == io.EOF &&
		len(fields) == 0 && in.revision != nil && in.mode != "" && in.hosts != nil
}

func domainPolicy(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if admin.CurrentID(c) == "" {
		response.Abort403(c)
		return
	}
	db := database.DB.WithContext(c.Request.Context())
	if c.Request.Method == http.MethodGet {
		policy, err := svc.GetDomainPolicy(db)
		if err != nil {
			response.Abort500(c, "无法读取 MCP 域名策略，请稍后重试")
			return
		}
		response.Data(c, policy)
		return
	}
	var in domainPolicyInput
	if !in.decode(c) {
		c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{"status": 1, "message": "请提供完整的 MCP 域名策略和版本号"})
		return
	}
	policy, err := svc.SetDomainPolicy(db, *in.revision, in.mode, in.hosts)
	switch {
	case err == nil:
		response.Data(c, policy)
	case errors.Is(err, svc.ErrInvalid):
		c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{"status": 1, "message": "请检查访问模式和域名列表，白名单需填写 1 至 256 个完整域名"})
	case errors.Is(err, svc.ErrConflict):
		c.AbortWithStatusJSON(http.StatusConflict, gin.H{"status": 1, "message": "MCP 域名策略已更新，请重新加载后再修改"})
	default:
		response.Abort500(c, "无法保存 MCP 域名策略，请稍后重试")
	}
}
