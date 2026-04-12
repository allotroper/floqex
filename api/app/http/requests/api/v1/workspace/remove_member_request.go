package workspace

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type RemoveMemberRequest struct {
	WorkspaceId string `valid:"workspace_id" uri:"workspace_id"`
	UserId      string `valid:"user_id" uri:"user_id"`
}

func RemoveMember(data interface{}, c *gin.Context) map[string][]string {
	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"user_id":      []string{"required", "snowflake"},
	}
	messages := govalidator.MapData{
		"workspace_id": []string{
			"required:工作空间 ID 为必填项",
			"snowflake:工作空间 ID 格式无效",
		},
		"user_id": []string{
			"required:用户 ID 为必填项",
			"snowflake:用户 ID 格式无效",
		},
	}
	return requests.Validation(data, rules, messages)
}
