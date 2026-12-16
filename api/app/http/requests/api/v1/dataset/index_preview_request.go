package dataset

import (
	"encoding/json"

	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/library/deepcore/store"
)

type IndexPreviewRequest struct {
	WorkspaceId    string          `valid:"workspace_id" uri:"workspace_id" json:"-"`
	StorageType    string          `json:"storage_type" valid:"storage_type"`
	StorageId      string          `json:"storage_id" valid:"storage_id"`
	IndexingMethod string          `json:"indexing_method" valid:"indexing_method"`
	ProcessRule    json.RawMessage `json:"process_rule" valid:"process_rule"`
}

func IndexPreview(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"workspace_id":    []string{"required", "snowflake"},
		"storage_type":    []string{"required"},
		"storage_id":      []string{"required"},
		"indexing_method": []string{"required", "in:" + store.IndexingMethodExpensive},
		"process_rule":    []string{"required"},
	}

	messages := govalidator.MapData{
		"workspace_id": []string{
			"required:工作空间 ID 为必填项",
			"snowflake:工作空间 ID 格式无效",
		},
		"storage_type": []string{
			"required:storage_type为必填项",
		},
		"storage_id": []string{
			"required:storage_id为必填项",
		},
		"indexing_method": []string{
			"required:indexing_method为必填项",
			"in:indexing_method只能是expensive",
		},
		"process_rule": []string{
			"required:process_rule为必填项",
		},
	}
	return requests.Validation(data, rules, messages)
}
