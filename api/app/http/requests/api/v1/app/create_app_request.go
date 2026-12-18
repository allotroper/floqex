package app

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/app/models/core_app"
)

type CreateAppRequest struct {
	WorkspaceId      string `valid:"workspace_id" uri:"workspace_id" json:"-"`
	Name             string `json:"name" valid:"name"`
	Mode             string `json:"mode" valid:"mode"`
	Description      string `json:"description" valid:"description"`
	WorkflowTemplate string `json:"workflow_template"`
	HarnessTemplate  string `json:"harness_template"`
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
	if errs := requests.Validation(data, rules, messages); len(errs) > 0 {
		return errs
	}
	req := data.(*CreateAppRequest)
	if req.WorkflowTemplate != "" && req.Mode != core_app.AppModeWorkflow {
		return map[string][]string{"workflow_template": {"工作流模板仅适用于工作流智能体"}}
	}
	if req.HarnessTemplate != "" && req.Mode != core_app.AppModeHarness {
		return map[string][]string{"harness_template": {"Harness 模板仅适用于 Harness 智能体"}}
	}
	return nil
}
