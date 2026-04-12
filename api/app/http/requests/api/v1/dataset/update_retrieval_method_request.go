package dataset

import (
	"encoding/json"
	"fmt"

	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/library/deepcore/store"
)

type UpdateRetrievalMethodRequest struct {
	Name            string          `json:"name" valid:"name"`
	Description     string          `json:"description" valid:"description"`
	DatasetId       string          `valid:"dataset_id" uri:"dataset_id"`
	EmbeddingModel  string          `json:"embedding_model"`
	ProviderId      string          `json:"embedding_provider_id" valid:"embedding_provider_id"`
	ProviderModelId string          `json:"embedding_provider_model_id" valid:"embedding_provider_model_id"`
	IndexingMethod  string          `json:"indexing_method" valid:"indexing_method"`
	RetrievalMethod json.RawMessage `json:"retrieval_method" valid:"retrieval_method"`
}

func UpdateRetrievalMethod(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"name":                        []string{"required", "max_cn:100"},
		"description":                 []string{"required", "max_cn:500"},
		"dataset_id":                  []string{"required", "snowflake"},
		"embedding_provider_id":       []string{"required", "snowflake"},
		"embedding_provider_model_id": []string{"required", "snowflake"},
		"indexing_method":             []string{"required", fmt.Sprintf("in:%s", store.IndexingMethodExpensive)},
		"retrieval_method":            []string{"required"},
	}
	messages := govalidator.MapData{
		"name": []string{
			"required:名称为必填项",
			"max_cn:名称不能超过50个字符",
		},
		"description": []string{
			"required:描述为必填项",
			"max_cn:描述不能超过500个字符",
		},
		"dataset_id": []string{
			"required:数据集 ID 为必填项",
			"snowflake:数据集 ID 格式无效",
		},
		"embedding_provider_id": []string{
			"required:embedding_provider_id为必填项",
			"snowflake:embedding_provider_id格式无效",
		},
		"embedding_provider_model_id": []string{
			"required:embedding_provider_model_id为必填项",
			"snowflake:embedding_provider_model_id格式无效",
		},
		"indexing_method": []string{
			"required:索引方式为必填项",
			"in:索引方式只能是 质量",
		},
		"process_rule": []string{
			"required:处理方式为必填项",
		},
	}
	return requests.Validation(data, rules, messages)
}
