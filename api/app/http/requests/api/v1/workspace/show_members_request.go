package workspace

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type ShowMembersRequest struct {
	WorkspaceId string `valid:"workspace_id" uri:"workspace_id"`
	Name        string `valid:"name" form:"name"`
	Page        string `valid:"page" form:"page"`
	PerPage     string `valid:"per_page" form:"per_page"`
}

func ShowMembers(data interface{}, c *gin.Context) map[string][]string {
	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"page":         []string{"numeric_between:1,99999"},
		"per_page":     []string{"numeric_between:1,10"},
	}
	messages := govalidator.MapData{
		"workspace_id": []string{
			"required:工作空间 ID 为必填项",
			"snowflake:工作空间 ID 格式无效",
		},
		"page": []string{
			"numeric_between:页码格式错误",
		},
		"per_page": []string{
			"numeric_between:每页最多 10 个成员",
		},
	}
	return requests.Validation(data, rules, messages)
}
