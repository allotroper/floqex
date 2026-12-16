package storage

import (
	"errors"
	"net/http"

	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/app/http/requests/api/v1/storage"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/models/upload_storage"
	"github.com/allotroper/floqex/api/app/services/attach"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/deepcore/extractor"
	"github.com/gin-gonic/gin"
)

type StorageController struct {
	controllers.BaseController
}

func (con *StorageController) UploadChunk(c *gin.Context) {
	// 在解析 multipart 前限制请求体，为表单字段保留空间。
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, attach.MaxDatasetFileSize+(1<<20))
	request := storage.UploadChunkRequest{}
	if ok := requests.Validate(c, &request, storage.UploadChunk); !ok {
		return
	}
	userID, workspaceID := auth.CurrentUID(c), c.Param("workspace_id")
	if userID == "" || workspaceID == "" {
		response.Abort403(c)
		return
	}

	file := upload_storage.UploadStorage{
		WorkspaceId: workspaceID,
		UserId:      &userID,
		Type:        request.Type,
		Key:         request.Key,
		UploadId:    request.UploadId,
		UploadFile:  extractor.UploadFile{Name: request.Name},
	}
	err := attach.UploadChunk(c.Request.Context(), &file, request.Chunk, request.Index, request.Total)
	if err != nil {
		switch {
		case errors.Is(err, attach.ErrDatasetFormat), errors.Is(err, attach.ErrDatasetSize), errors.Is(err, attach.ErrDatasetChunk):
			response.Error(c, err)
		default:
			response.Abort500(c, "文件上传失败，请重新上传")
		}
		return
	}

	result := gin.H{"key": file.Key, "upload_id": file.UploadId}
	if file.Hash != nil {
		result["storage"] = file
	}
	response.Data(c, result)
}
