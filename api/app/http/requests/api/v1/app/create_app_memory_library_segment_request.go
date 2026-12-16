package app

import (
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type CreateAppMemoryLibrarySegmentRequest struct {
	WorkspaceId string   `valid:"workspace_id" uri:"workspace_id" json:"-"`
	AppId       string   `valid:"app_id" uri:"app_id" json:"-"`
	LibraryId   string   `valid:"library_id" uri:"library_id" json:"-"`
	Content     string   `json:"content" valid:"content"`
	Keywords    []string `json:"keywords" valid:"-"`
	SegmentType string   `json:"segment_type" valid:"-"`
	MemoryType  string   `json:"memory_type" valid:"-"`
}

func CreateAppMemoryLibrarySegment(data interface{}, c *gin.Context) map[string][]string {
	rules := govalidator.MapData{
		"workspace_id": []string{"required", "snowflake"},
		"app_id":       []string{"required", "snowflake"},
		"library_id":   []string{"required", "snowflake"},
		"content":      []string{"required"},
	}
	messages := govalidator.MapData{
		"workspace_id": []string{
			"required:工作空间 ID 为必填项",
			"snowflake:工作空间 ID 格式无效",
		},
		"app_id": []string{
			"required:应用 ID 为必填项",
			"snowflake:应用 ID 格式无效",
		},
		"library_id": []string{
			"required:记忆库 ID 为必填项",
			"snowflake:记忆库 ID 格式无效",
		},
		"content": []string{
			"required:分段内容必填",
		},
	}
	return requests.Validation(data, rules, messages)
}
