package dataset

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type DeleteDatasetRequest struct {
	DatasetId string `valid:"dataset_id" uri:"dataset_id"`
}

func DeleteDataset(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"dataset_id": []string{"required", "snowflake"},
	}
	messages := govalidator.MapData{
		"dataset_id": []string{
			"required:数据集 ID 为必填项",
			"snowflake:数据集 ID 格式无效",
		},
	}
	return requests.Validation(data, rules, messages)
}
