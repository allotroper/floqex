package dataset

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type GetSimplePageDocumentRequest struct {
	DatasetId string `valid:"dataset_id" uri:"dataset_id" json:"-"`
	Name      string `json:"name" valid:"name"`
}

func GetSimplePageDocument(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"dataset_id": []string{"required", "snowflake"},
		"name":       []string{"min_cn:1", "max_cn:255"},
	}
	messages := govalidator.MapData{
		"dataset_id": []string{
			"required:数据集 ID 为必填项",
			"snowflake:数据集 ID 格式无效",
		},
		"name": []string{
			"min_cn:名称长度需大于 1",
			"max_cn:名称长度不能超过 255",
		},
	}
	return requests.Validation(data, rules, messages)
}
