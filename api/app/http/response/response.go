package response

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"net/http"
	"strings"
)

func JSON(c *gin.Context, data interface{}) {
	c.JSON(http.StatusOK, data)
}

func Success(c *gin.Context) {
	JSON(c, gin.H{
		"status":  0,
		"message": "操作成功！",
		"data":    []string{},
	})
}

func Data(c *gin.Context, data interface{}, msg ...string) {
	JSON(c, gin.H{
		"status":  0,
		"message": defaultMessage("", msg...),
		"data":    data,
	})
}

func Created(c *gin.Context, data interface{}) {
	c.JSON(http.StatusCreated, gin.H{
		"status":  0,
		"message": "创建成功！",
		"data":    data,
	})
}

func Updated(c *gin.Context, data interface{}) {
	c.JSON(http.StatusOK, gin.H{
		"status":  0,
		"message": "修改成功！",
		"data":    data,
	})
}

func CreatedJSON(c *gin.Context, data interface{}) {
	c.JSON(http.StatusCreated, data)
}

// SSEFrame keeps the event name and its JSON data in one write, including
// when the stream has a concurrent heartbeat.
func SSEFrame(name string, data any) (string, error) {
	if strings.ContainsAny(name, "\r\n\x00") {
		return "", errors.New("invalid SSE event name")
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	if name == "" {
		return "data: " + string(payload) + "\n\n", nil
	}
	return "event: " + name + "\ndata: " + string(payload) + "\n\n", nil
}

func StreamData(c *gin.Context, data interface{}) {
	frame, err := SSEFrame("", data)
	if err != nil {
		return
	}
	c.Writer.WriteString(frame)
	c.Writer.Flush()
}

func Abort404(c *gin.Context, msg ...string) {
	c.AbortWithStatusJSON(http.StatusNotFound, gin.H{
		"message": defaultMessage("数据不存在，请确定请求正确", msg...),
		"status":  1,
		"data":    []string{},
	})
}

func Abort403(c *gin.Context, msg ...string) {
	c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
		"message": defaultMessage("权限不足，请确定您有对应的权限", msg...),
		"status":  1,
		"data":    []string{},
	})
}

func Abort500(c *gin.Context, msg ...string) {
	c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
		"message": defaultMessage("服务器内部错误，请稍后再试", msg...),
		"status":  1,
		"data":    []string{},
	})
}

func BadRequest(c *gin.Context, err error, msg ...string) {
	logger.LogIf(err)
	c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{
		"message": fmt.Sprintf("%s: %s", defaultMessage("请求解析错误，请确认请求格式是否正确", msg...), err.Error()),
		"status":  1,
		"data":    []string{},
	})
}

func Error(c *gin.Context, err error, msg ...string) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		Abort404(c)
		return
	}

	c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{
		"message": fmt.Sprintf("%s %s", defaultMessage("", msg...), err.Error()),
		"status":  1,
		"data":    []string{},
	})
}

func ValidationError(c *gin.Context, errors map[string][]string) {
	c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{
		"message": func(errors map[string][]string) string {
			msg := ""
			if len(errors) == 0 {
				return "请求验证不通过"
			}
			for _, e := range errors {
				for _, v := range e {
					msg += v + "\n"
				}
			}
			return strings.Trim(msg, "\n")
		}(errors),
		"errors": errors,
		"status": 3,
		"data":   []string{},
	})
}

func Unauthorized(c *gin.Context, msg ...string) {
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
		"status":  999,
		"message": defaultMessage("Unauthorized", msg...),
		"data":    []string{},
	})
}

func Forbidden(c *gin.Context, msg ...string) {
	c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
		"status":  998,
		"message": defaultMessage("Forbidden", msg...),
		"data":    []string{},
	})
}

func defaultMessage(defaultMsg string, msg ...string) (message string) {
	if len(msg) > 0 {
		message = msg[0]
	} else {
		message = defaultMsg
	}
	return
}

func SetEventStreamHeaders(c *gin.Context) {
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("Transfer-Encoding", "chunked")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
}
