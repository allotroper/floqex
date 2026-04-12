package provider

import (
	"encoding/json"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider"
)

type UpdateProviderRequest struct {
	WorkspaceId string           `valid:"workspace_id" uri:"workspace_id"`
	ProviderId  string           `valid:"provider_id" uri:"provider_id"`
	Provider    string           `json:"provider" valid:"provider"`
	Settings    json.RawMessage  `json:"settings" valid:"settings"`
	Remark      string           `json:"remark" valid:"remark"`
	IsAvailable govalidator.Bool `json:"is_available" valid:"is_available"`
}

func UpdateProvider(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"provider_id":  []string{"required", "snowflake"},
		"provider":     []string{"required", "in:" + strings.Join(model_provider.ProviderNames(), ",")},
		"settings":     []string{"required"},
		"remark":       []string{"required", "max_cn:50"},
		"is_available": []string{"bool"},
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
		"provider": []string{
			"required:模型资源提供者为必填项",
			"in:请选择正确的模型资源提供者类型",
		},
		"settings": []string{
			"required:设置项为必填项",
		},
		"remark": []string{
			"required:备注为必填项",
			"max_cn:备注长度不能超过50个字",
		},
		"is_available": []string{
			"bool:请选择正确的模型资源可用状态",
		},
	}
	return requests.Validation(data, rules, messages)
}
