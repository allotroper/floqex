package dataset

import (
	"encoding/json"

	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type UpdateProcessRuleRequest struct {
	WorkspaceId string          `valid:"workspace_id" uri:"workspace_id" json:"-"`
	DatasetId   string          `valid:"dataset_id" uri:"dataset_id" json:"-"`
	ProcessRule json.RawMessage `json:"process_rule" valid:"process_rule"`
}

func UpdateProcessRule(data interface{}, c *gin.Context) map[string][]string {
	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"dataset_id":   []string{"required", "snowflake"},
		"process_rule": []string{"required"},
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
		"process_rule": []string{
			"required:process_rule为必填项",
		},
	}
	return requests.Validation(data, rules, messages)
}
