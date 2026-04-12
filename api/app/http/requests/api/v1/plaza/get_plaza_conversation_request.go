package plaza

import (
	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"
)

type GetPlazaConversationRequest struct {
	WorkspaceId    string `valid:"workspace_id" uri:"workspace_id"`
	AppId          string `valid:"app_id" uri:"app_id"`
	ConversationId string `valid:"conversation_id" uri:"conversation_id"`
}

func GetPlazaConversation(data interface{}, c *gin.Context) map[string][]string {
	rules := govalidator.MapData{
		"workspace_id":    []string{"required", "snowflake"},
		"app_id":          []string{"required", "snowflake"},
		"conversation_id": []string{"required", "snowflake"},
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
		"conversation_id": []string{
			"required:会话 ID 为必填项",
			"snowflake:会话 ID 格式无效",
		},
	}
	return requests.Validation(data, rules, messages)
}
