package app

import (
	"encoding/json"

	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"
)

type RunAppWorkflowRequest struct {
	Attachments attachments.Inputs `json:"attachments,omitempty"`
	WorkspaceID string             `valid:"workspace_id" uri:"workspace_id" json:"-"`
	AppID       string             `valid:"app_id" uri:"app_id" json:"-"`
	Inputs      json.RawMessage    `valid:"inputs" json:"inputs"`
}

func RunAppWorkflow(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"app_id":       []string{"required", "snowflake"},
		"inputs":       []string{"required"},
	}
	if p, ok := data.(*RunAppWorkflowRequest); ok && len(p.Attachments) > 0 {
		delete(rules, "inputs")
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
		"inputs": []string{
			"required:输入为必填项",
		},
	}
	return requests.Validation(data, rules, messages)
}
