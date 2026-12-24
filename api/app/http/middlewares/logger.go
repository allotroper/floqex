package middlewares

import (
	"bytes"
	"io"
	"strings"
	"time"

	"github.com/allotroper/floqex/api/library/helpers"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"go.uber.org/zap"
)

type responseBodyWriter struct {
	gin.ResponseWriter
	body *bytes.Buffer
}

func (r responseBodyWriter) Write(b []byte) (int, error) {
	r.body.Write(b)
	return r.ResponseWriter.Write(b)
}

// Logger 记录请求日志
func Logger() gin.HandlerFunc {
	return func(c *gin.Context) {

		// Credentials and tokens must never be buffered in the access log.
		path := c.Request.URL.Path
		sensitive := strings.HasPrefix(path, "/admin/") || strings.HasPrefix(path, "/v1/auth/") ||
			path == "/v1/user" || strings.HasPrefix(path, "/v1/user/") ||
			strings.HasPrefix(path, "/v1/plaza/") || strings.HasPrefix(path, "/v1/external/") ||
			strings.HasPrefix(path, "/v1/workspace/") && (strings.Contains(path, "/api-keys") || strings.Contains(path, "/providers") || strings.Contains(path, "/workflows/") ||
				strings.Contains(path, "/mcp") || strings.Contains(path, "/approvals") || strings.Contains(path, "/skills") || strings.Contains(path, "/skill-grants") ||
				strings.Contains(path, "/harness/") || strings.Contains(path, "/runs/") || strings.HasSuffix(path, "/release"))
		if prefix, _, ok := strings.Cut(path, "/harness/submissions/"); ok {
			path = prefix + "/harness/submissions/:request_id"
		}
		if prefix, suffix, ok := strings.Cut(path, "/attachments/"); ok && strings.HasPrefix(prefix, "/v1/workspace/") {
			sensitive = true
			if suffix != "check-upload" {
				path = prefix + "/attachments/:file_id/content"
			}
		} else if strings.HasPrefix(path, "/v1/workspace/") && strings.HasSuffix(path, "/attachments") {
			sensitive = true
		}
		// 获取 response 内容
		w := &responseBodyWriter{body: &bytes.Buffer{}, ResponseWriter: c.Writer}
		if !sensitive {
			c.Writer = w
		}

		// 获取请求数据
		var requestBody []byte
		if !sensitive && c.Request.Body != nil {
			// c.Request.Body 是一个 buffer 对象，只能读取一次
			requestBody, _ = io.ReadAll(c.Request.Body)
			// 读取后，重新赋值 c.Request.Body ，以供后续的其他操作
			c.Request.Body = io.NopCloser(bytes.NewBuffer(requestBody))
		}

		// 设置开始时间
		start := time.Now()
		c.Next()

		// 开始记录日志的逻辑
		cost := time.Since(start)
		responStatus := c.Writer.Status()

		logFields := []zap.Field{
			zap.Int("status", responStatus),
			zap.String("request", c.Request.Method+" "+path),

			zap.String("ip", c.ClientIP()),
			zap.String("user-agent", c.Request.UserAgent()),
			zap.String("time", helpers.MicrosecondsStr(cost)),
		}
		if !sensitive {
			logFields = append(logFields, zap.String("errors", c.Errors.ByType(gin.ErrorTypePrivate).String()))
		}
		if !sensitive && (c.Request.Method == "POST" || c.Request.Method == "PUT" || c.Request.Method == "DELETE") {
			// 请求的内容
			logFields = append(logFields, zap.String("Request Body", string(requestBody)))

			// 响应的内容
			logFields = append(logFields, zap.String("Response Body", w.body.String()))
		}

		if responStatus > 400 && responStatus <= 499 {
			// 除了 StatusBadRequest 以外，warning 提示一下，常见的有 403 404，开发时都要注意
			logger.Warn("HTTP Warning "+cast.ToString(responStatus), logFields...)
		} else if responStatus >= 500 && responStatus <= 599 {
			// 除了内部错误，记录 error
			logger.Error("HTTP Error "+cast.ToString(responStatus), logFields...)
		} else {
			logger.Debug("HTTP Access Log", logFields...)
		}
	}
}
