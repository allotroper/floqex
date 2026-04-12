package dataset

import (
	"encoding/json"

	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type HitTestingRequest struct {
	WorkspaceId     string          `valid:"workspace_id" uri:"workspace_id"`
	DatasetId       string          `valid:"dataset_id" uri:"dataset_id"`
	Query           string          `json:"query" valid:"query"`
	RetrievalMethod json.RawMessage `json:"retrieval_method" valid:"retrieval_method"`
}

func HitTesting(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"workspace_id":     []string{"required", "snowflake"},
		"dataset_id":       []string{"required", "snowflake"},
		"query":            []string{"required"},
		"retrieval_method": []string{"required"},
	}
	messages := govalidator.MapData{
		"workspace_id": []string{
			"required:工作空间 ID 为必填项",
			"snowflake:工作空间 ID 格式无效",
		},
		"dataset_id": []string{
			"required:数据集 ID 为必填项",
			"snowflake:数据集 ID 格式无效",
		},
		"query": []string{
			"required:query为必填项",
		},
		"retrieval_method": []string{
			"required:retrieval_method为必填项",
		},
	}
	return requests.Validation(data, rules, messages)
}
