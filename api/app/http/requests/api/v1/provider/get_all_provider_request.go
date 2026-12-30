package provider

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider"
)

type GetAllProviderRequest struct {
	WorkspaceId string `valid:"workspace_id" uri:"workspace_id" form:"-"`
	ModelType   string `valid:"model_type" form:"model_type"`
}

func GetAllProvider(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"model_type":   []string{"in:" + strings.Join(model_provider.ProviderTypes(), ",")},
	}
	messages := govalidator.MapData{
		"workspace_id": []string{
			"required:工作空间 ID 为必填项",
			"snowflake:工作空间 ID 格式无效",
		},
		"model_type": []string{
			"in:模型类型无效",
		},
	}
	return requests.Validation(data, rules, messages)
}
