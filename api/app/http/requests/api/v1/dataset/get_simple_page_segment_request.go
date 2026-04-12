package dataset

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type GetSimplePageSegmentRequest struct {
	DatasetId  string `valid:"dataset_id" uri:"dataset_id"`
	DocumentId string `valid:"document_id" uri:"document_id"`
}

func GetSimplePageSegment(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"dataset_id":  []string{"required", "snowflake"},
		"document_id": []string{"required", "snowflake"},
	}
	messages := govalidator.MapData{
		"dataset_id": []string{
			"required:数据集 ID 为必填项",
			"snowflake:数据集 ID 格式无效",
		},
		"document_id": []string{
			"required:文档 ID 为必填项",
			"snowflake:文档 ID 格式无效",
		},
	}
	return requests.Validation(data, rules, messages)
}
