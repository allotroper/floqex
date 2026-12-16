package dataset

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type CreateDocumentRequest struct {
	WorkspaceId string `valid:"workspace_id" uri:"workspace_id" json:"-"`
	DatasetId   string `valid:"dataset_id" uri:"dataset_id" json:"-"`
	SourceType  string `json:"source_type" valid:"source_type"`
	SourceId    string `json:"source_id" valid:"source_id"`
}

func CreateDocument(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"dataset_id":   []string{"required", "snowflake"},
		"source_type":  []string{"required"},
		"source_id":    []string{"required"},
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
		"source_type": []string{
			"required:source_type为必填项",
		},
		"source_id": []string{
			"required:source_id为必填项",
		},
	}
	return requests.Validation(data, rules, messages)
}
