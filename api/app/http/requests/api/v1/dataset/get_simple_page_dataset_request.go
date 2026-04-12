package dataset

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type GetSimplePageDatasetRequest struct {
	WorkspaceId string `valid:"workspace_id" uri:"workspace_id"`
	Name        string `json:"name" valid:"name"`
}

func GetSimplePageDataset(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"name":         []string{"min_cn:1", "max_cn:255"},
	}
	messages := govalidator.MapData{
		"workspace_id": []string{
			"required:工作空间 ID 为必填项",
			"snowflake:工作空间 ID 格式无效",
		},
		"name": []string{
			"min_cn:名称长度需大于 1",
			"max_cn:名称长度不能超过 255",
		},
	}
	return requests.Validation(data, rules, messages)
}
