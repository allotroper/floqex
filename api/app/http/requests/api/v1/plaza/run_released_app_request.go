package plaza

import (
	"encoding/json"
	"strings"

	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"
)

type RunReleasedAppRequest struct {
	Attachments    attachments.Inputs `json:"attachments,omitempty"`
	WorkspaceId    string             `valid:"workspace_id" uri:"workspace_id" json:"-"`
	AppId          string             `valid:"app_id" uri:"app_id" json:"-"`
	Query          string             `valid:"query" json:"query"`
	ConversationID string             `valid:"conversation_id" json:"conversation_id"`
	Inputs         json.RawMessage    `json:"inputs"`
}

func RunReleasedApp(data interface{}, c *gin.Context) map[string][]string {
	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"app_id":       []string{"required", "snowflake"},

		"conversation_id": []string{"min:0", "max:64"},
	}
	messages := govalidator.MapData{
		"workspace_id": []string{
			"required:工作空间 ID 为必填项",
			"snowflake:工作空间 ID 格式无效",
		},
		"app_id": []string{
			"required:应用 ID 为必填项",
			"snowflake:应用 ID 格式无效",
		},
		"query": []string{
			"required:query 为必填项",
		},
		"conversation_id": []string{
			"max:会话 ID 长度不能超过 64",
		},
	}
	errs := requests.Validation(data, rules, messages)
	if p, ok := data.(*RunReleasedAppRequest); ok && len(p.Attachments) == 0 && strings.TrimSpace(p.Query) == "" {
		if errs == nil {
			errs = map[string][]string{}
		}
		errs["query"] = []string{"请输入问题或上传附件"}
	}
	return errs
}
