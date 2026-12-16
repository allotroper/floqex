package provider

import (
	"encoding/json"

	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type AddProviderModelRequest struct {
	WorkspaceId string          `valid:"workspace_id" uri:"workspace_id" json:"-"`
	ProviderId  string          `valid:"provider_id" uri:"provider_id" json:"-"`
	Model       json.RawMessage `json:"model" valid:"model"`
}

func AddProviderModel(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"provider_id":  []string{"required", "snowflake"},
		"model":        []string{"required"},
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
		"model": []string{
			"required:模型为必填项",
		},
	}
	return requests.Validation(data, rules, messages)
}
