package app

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type StopAppWorkflowRequest struct {
	WorkspaceID string `valid:"workspace_id" uri:"workspace_id"`
	AppID       string `valid:"app_id" uri:"app_id"`
	RunID       string `valid:"run_id" uri:"run_id"`
}

func StopAppWorkflow(data interface{}, c *gin.Context) map[string][]string {
	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"app_id":       []string{"required", "snowflake"},
		"run_id":       []string{"required", "min:8"},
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
		"run_id": []string{
			"required:运行 ID 为必填项",
			"min:运行 ID 格式无效",
		},
	}
	return requests.Validation(data, rules, messages)
}
