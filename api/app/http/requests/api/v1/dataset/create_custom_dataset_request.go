package dataset

import (
	"encoding/json"

	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/library/deepcore/store"
)

type CreateCustomDatasetRequest struct {
	WorkspaceId     string          `valid:"workspace_id" uri:"workspace_id" json:"-"`
	SourceType      string          `json:"source_type" valid:"source_type"`
	SourceId        string          `json:"source_id" valid:"source_id"`
	EmbeddingModel  string          `json:"embedding_model"`
	ProviderId      string          `json:"embedding_provider_id" valid:"embedding_provider_id"`
	ProviderModelId string          `json:"embedding_provider_model_id" valid:"embedding_provider_model_id"`
	IndexingMethod  string          `json:"indexing_method" valid:"indexing_method"`
	ProcessRule     json.RawMessage `json:"process_rule" valid:"process_rule"`
	RetrievalMethod json.RawMessage `json:"retrieval_method" valid:"retrieval_method"`
}

func CreateCustomDataset(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"workspace_id":                []string{"required", "snowflake"},
		"source_type":                 []string{"required"},
		"source_id":                   []string{"required"},
		"embedding_provider_id":       []string{"required", "snowflake"},
		"embedding_provider_model_id": []string{"required", "snowflake"},
		"indexing_method":             []string{"required", "in:" + store.IndexingMethodExpensive},
		"process_rule":                []string{"required"},
		"retrieval_method":            []string{"required"},
	}
	messages := govalidator.MapData{
		"workspace_id": []string{
			"required:工作空间 ID 为必填项",
			"snowflake:工作空间 ID 格式无效",
		},
		"source_type": []string{
			"required:source_type为必填项",
		},
		"source_id": []string{
			"required:source_id为必填项",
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
			"required:indexing_method为必填项",
			"in:indexing_method只能是expensive",
		},
		"process_rule": []string{
			"required:process_rule为必填项",
		},
		"retrieval_method": []string{
			"required:retrieval_method为必填项",
		},
	}
	return requests.Validation(data, rules, messages)
}
