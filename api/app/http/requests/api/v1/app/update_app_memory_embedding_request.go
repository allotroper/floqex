package app

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type UpdateAppMemoryEmbeddingRequest struct {
	WorkspaceId              string `valid:"workspace_id" uri:"workspace_id"`
	AppId                    string `valid:"app_id" uri:"app_id"`
	EmbeddingProviderId      string `json:"embedding_provider_id" valid:"embedding_provider_id"`
	EmbeddingProviderModelId string `json:"embedding_provider_model_id" valid:"embedding_provider_model_id"`
}

func UpdateAppMemoryEmbedding(data interface{}, c *gin.Context) map[string][]string {
	rules := govalidator.MapData{
		"workspace_id":                []string{"required", "snowflake"},
		"app_id":                      []string{"required", "snowflake"},
		"embedding_provider_id":       []string{"required", "snowflake"},
		"embedding_provider_model_id": []string{"required", "snowflake"},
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
		"embedding_provider_id": []string{
			"required:embedding 供应 ID 为必填项",
			"snowflake:embedding 供应 ID 格式无效",
		},
		"embedding_provider_model_id": []string{
			"required:embedding 模型 ID 为必填项",
			"snowflake:embedding 模型 ID 格式无效",
		},
	}
	return requests.Validation(data, rules, messages)
}
