package app

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type GetAppMemoryConfigRequest struct {
	WorkspaceId string `valid:"workspace_id" uri:"workspace_id"`
	AppId       string `valid:"app_id" uri:"app_id"`
}

func GetAppMemoryConfig(data interface{}, c *gin.Context) map[string][]string {
	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"app_id":       []string{"required", "snowflake"},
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
	}
	return requests.Validation(data, rules, messages)
}
