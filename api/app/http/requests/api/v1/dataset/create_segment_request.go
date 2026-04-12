package dataset

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type CreateSegmentRequest struct {
	WorkspaceId string    `valid:"workspace_id" uri:"workspace_id"`
	DatasetId   string    `valid:"dataset_id" uri:"dataset_id"`
	DocumentId  string    `valid:"document_id" uri:"document_id"`
	Content     string    `json:"content" valid:"content"`
	Keywords    *[]string `json:"keywords" valid:"keywords"`
}

func CreateSegment(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"dataset_id":   []string{"required", "snowflake"},
		"document_id":  []string{"required", "snowflake"},
		"content":      []string{"required"},
		"keywords":     []string{""},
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
		"document_id": []string{
			"required:文档 ID 为必填项",
			"snowflake:文档 ID 格式无效",
		},
		"content": []string{
			"required:段落内容必填",
		},
	}
	return requests.Validation(data, rules, messages)
}
