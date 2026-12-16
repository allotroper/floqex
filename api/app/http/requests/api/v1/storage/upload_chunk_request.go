package storage

import (
	"mime/multipart"

	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"

	"github.com/allotroper/floqex/api/app/http/requests"
)

type UploadChunkRequest struct {
	WorkspaceId string                `uri:"workspace_id" valid:"workspace_id"`
	Chunk       *multipart.FileHeader `form:"chunk" valid:"chunk"`
	Index       int                   `form:"index" valid:"index"`
	Total       int                   `form:"total" valid:"total"`
	Type        string                `form:"type" valid:"type"`
	Name        string                `form:"name" valid:"name"`
	SHA256      *string               `form:"sha256"`
	Key         *string               `form:"key" valid:"key"`
	UploadId    *string               `form:"upload_id" valid:"upload_id"`
}

func UploadChunk(data interface{}, c *gin.Context) map[string][]string {
	rules := govalidator.MapData{
		"file:chunk": []string{"required"},
		"type":       []string{"required", "in:datasets"},
		"name":       []string{"required"},
		"index":      []string{"required", "numeric"},
		"total":      []string{"required", "numeric"},
	}

	messages := govalidator.MapData{
		"file:chunk": []string{
			"required:缺少文件",
		},
		"type": []string{
			"required:缺少类型",
		},
		"name": []string{
			"required:缺少名称",
		},
		"index": []string{
			"required:缺少索引",
		},
		"total": []string{
			"required:缺少总数",
		},
	}
	return requests.ValidateFile(c, data, rules, messages)
}
