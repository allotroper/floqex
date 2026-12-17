package app

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type CreateAppRequest struct {
	WorkspaceId      string `valid:"workspace_id" uri:"workspace_id" json:"-"`
	Name             string `json:"name" valid:"name"`
	Mode             string `json:"mode" valid:"mode"`
	Description      string `json:"description" valid:"description"`
	WorkflowTemplate string `json:"workflow_template"`
}

func CreateApp(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"name":         []string{"required"},
		"mode":         []string{"required", "in:normal,workflow,harness"},
	}
	messages := govalidator.MapData{
		"workspace_id": []string{
			"required:工作空间 ID 为必填项",
			"snowflake:工作空间 ID 格式无效",
		},
		"name": []string{
			"required:名称为必填项",
		},
		"mode": []string{
			"required:模式为必填项",
		},
	}
	return requests.Validation(data, rules, messages)
}
