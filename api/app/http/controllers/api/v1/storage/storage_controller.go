package storage

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/app/http/requests/api/v1/storage"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/models/upload_storage"
	"github.com/allotroper/floqex/api/app/services/attach"
	"github.com/allotroper/floqex/api/app/services/filepolicy"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/extractor"
	"github.com/gin-gonic/gin"
)

type StorageController struct {
	controllers.BaseController
}

func (con *StorageController) CheckUpload(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	userID, workspaceID := auth.CurrentUID(c), c.Param("workspace_id")
	if userID == "" || workspaceID == "" {
		response.Abort403(c)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
	var input struct {
		Name   string `json:"name" binding:"required,max=255"`
		Size   int64  `json:"file_size" binding:"required"`
		SHA256 string `json:"sha256" binding:"required"`
	}
	if c.ShouldBindJSON(&input) != nil {
		response.Error(c, errors.New("请提供文件名、大小和 SHA-256 摘要"))
		return
	}
	ctx := c.Request.Context()
	settings, err := filepolicy.Resolve(database.DB.WithContext(ctx), workspaceID)
	if err != nil {
		response.Abort500(c, "暂时无法读取上传限制，请稍后重试")
		return
	}
	file, err := attach.CheckUpload(ctx, workspaceID, userID, input.Name, input.Size, input.SHA256, settings.Limits)
	if err != nil {
		uploadError(c, err, settings.MaxFileSizeMB)
		return
	}
	if file == nil {
		response.Data(c, gin.H{"reused": false})
		return
	}
	response.Data(c, gin.H{"reused": true, "storage": uploadInfo(file)})
}

func (con *StorageController) UploadChunk(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	userID, workspaceID := auth.CurrentUID(c), c.Param("workspace_id")
	if userID == "" || workspaceID == "" {
		response.Abort403(c)
		return
	}

	ctx := c.Request.Context()
	settings, err := filepolicy.Resolve(database.DB.WithContext(ctx), workspaceID)
	if err != nil {
		response.Abort500(c, "暂时无法读取上传限制，请稍后重试")
		return
	}
	// Bound the multipart body before the framework buffers the file.
	bodyLimit := int64(min(settings.MaxFileSizeMB, settings.ChunkSizeMB)+1) << 20
	if c.Request.ContentLength > bodyLimit {
		response.Error(c, fmt.Errorf("单个文件最多 %d MiB，分块大小为 %d MiB，请重新上传", settings.MaxFileSizeMB, settings.ChunkSizeMB))
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, bodyLimit)
	request := storage.UploadChunkRequest{}
	if ok := requests.Validate(c, &request, storage.UploadChunk); !ok {
		return
	}
	file := upload_storage.UploadStorage{
		WorkspaceId:   workspaceID,
		UserId:        &userID,
		Type:          request.Type,
		ContentSHA256: request.SHA256,
		Key:           request.Key,
		UploadId:      request.UploadId,
		UploadFile:    extractor.UploadFile{Name: request.Name},
	}
	reused, err := attach.UploadChunk(ctx, &file, request.Chunk, request.Index, request.Total, settings.Limits)
	if err != nil {
		uploadError(c, err, settings.MaxFileSizeMB)
		return
	}

	result := gin.H{"reused": reused}
	if !reused {
		result["key"], result["upload_id"] = file.Key, file.UploadId
	}
	if file.Hash != nil {
		result["storage"] = uploadInfo(&file)
	}
	response.Data(c, result)
}

func uploadInfo(file *upload_storage.UploadStorage) gin.H {
	return gin.H{"id": file.ID, "name": file.Name, "extension": file.Extension, "file_size": file.FileSize, "mime_type": file.MimeType}
}

func uploadError(c *gin.Context, err error, maxMB int) {
	switch {
	case errors.Is(err, attach.ErrDatasetSize):
		response.Error(c, fmt.Errorf("文件不能为空，且不能超过 %d MiB", maxMB))
	case errors.Is(err, attach.ErrDatasetFormat), errors.Is(err, attach.ErrDatasetChunk), errors.Is(err, attach.ErrUploadDigest):
		response.Error(c, err)
	case errors.Is(err, attach.ErrUploadCheckPending):
		c.AbortWithStatusJSON(http.StatusConflict, gin.H{"status": 1, "code": "UPLOAD_CHECK_PENDING", "message": err.Error()})
	case errors.Is(err, attach.ErrUploadArchived):
		c.AbortWithStatusJSON(http.StatusConflict, gin.H{"status": 1, "code": "UPLOAD_ARCHIVED", "message": err.Error()})
	default:
		response.Abort500(c, "文件校验或上传失败，请重试")
	}
}
