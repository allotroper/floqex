package workspace

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type JoinWorkspaceRequest struct {
	Code string `json:"code" valid:"code"`
}

func JoinWorkspace(data interface{}, c *gin.Context) map[string][]string {
	rules := govalidator.MapData{
		"code": []string{"required"},
	}
	messages := govalidator.MapData{
		"code": []string{
			"required:邀请码为必填项",
		},
	}
	return requests.Validation(data, rules, messages)
}
