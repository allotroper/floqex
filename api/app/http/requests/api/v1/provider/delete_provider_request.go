package provider

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type DeleteProviderRequest struct {
	WorkspaceId string `valid:"workspace_id" uri:"workspace_id"`
	ProviderId  string `valid:"provider_id" uri:"provider_id"`
}

func DeleteProvider(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"provider_id":  []string{"required", "snowflake"},
	}
	messages := govalidator.MapData{
		"workspace_id": []string{
			"required:工作空间 ID 为必填项",
			"snowflake:工作空间 ID 格式无效",
		},
		"provider_id": []string{
			"required:提供商 ID 为必填项",
			"snowflake:提供商 ID 格式无效",
		},
	}
	return requests.Validation(data, rules, messages)
}
