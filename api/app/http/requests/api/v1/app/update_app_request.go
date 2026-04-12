package app

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type UpdateAppRequest struct {
	WorkspaceId string `valid:"workspace_id" uri:"workspace_id"`
	AppId       string `valid:"app_id" uri:"app_id"`
	Name        string `json:"name" valid:"name"`
	Description string `json:"description" valid:"description"`
}

func UpdateApp(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"app_id":       []string{"required", "snowflake"},
		"name":         []string{"required"},
	}
	messages := govalidator.MapData{
		"name": []string{
			"required:名称为必填项",
		},
		"app_id": []string{
			"required:应用 ID 为必填项",
			"snowflake:应用 ID 格式无效",
		},
		"workspace_id": []string{
			"required:工作空间 ID 为必填项",
			"snowflake:工作空间 ID 格式无效",
		},
	}
	return requests.Validation(data, rules, messages)
}
