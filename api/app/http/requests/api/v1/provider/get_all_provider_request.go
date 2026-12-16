package provider

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
)

type GetAllProviderRequest struct {
	WorkspaceId string `valid:"workspace_id" uri:"workspace_id" form:"-"`
	ModelType   string `valid:"model_type" form:"model_type"`
}

func GetAllProvider(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"model_type":   []string{"in:" + constant.LLM + "," + constant.TextEmbedding + "," + constant.Reranker},
	}
	messages := govalidator.MapData{
		"workspace_id": []string{
			"required:工作空间 ID 为必填项",
			"snowflake:工作空间 ID 格式无效",
		},
		"model_type": []string{
			"in:model_type 仅支持 llm、text-embedding 或 reranker",
		},
	}
	return requests.Validation(data, rules, messages)
}
