package workspace

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type CreateWorkspaceRequest struct {
	Name string `json:"name" valid:"name"`
}

func CreateWorkspace(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"name": []string{"required"},
	}
	messages := govalidator.MapData{
		"name": []string{
			"required:名称为必填项",
		},
	}
	return requests.Validation(data, rules, messages)
}
