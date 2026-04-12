package storage

import (
	"context"
	"errors"
	"strings"

	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/app/http/requests/api/v1/storage"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/upload_storage"
	"github.com/allotroper/floqex/api/app/services/attach"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/deepcore/extractor"
	"github.com/allotroper/floqex/api/library/helpers"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/allotroper/floqex/api/library/snowflake"
	libstorage "github.com/allotroper/floqex/api/library/storage"
	"github.com/gin-gonic/gin"
	"github.com/minio/minio-go/v7"
)

type StorageController struct {
	controllers.BaseController
}

func (con *StorageController) UploadChunk(c *gin.Context) {
	request := storage.UploadChunkRequest{}
	if ok := requests.Validate(c, &request, storage.UploadChunk); !ok {
		return
	}

	chunk, _ := request.Chunk.Open()
	defer chunk.Close()

	var m, ext string
	var err error
	if request.Index == 1 {
		m, ext, err = helpers.GetFileContentType(chunk)
		if m != "application/vnd.openxmlformats-officedocument.wordprocessingml.document" &&
			m != "application/msword" &&
			m != "application/pdf" &&
			!strings.Contains(m, "text/plain") ||
			err != nil {

			err := errors.New("不支持的文件格式")
			response.Error(c, err, m+" "+err.Error())
			return
		}
	}

	userId := auth.CurrentUID(c)

	filename, uploadId, key, err := attach.UploadChunk(
		userId,
		chunk,
		request.Chunk.Size,
		nil,
		nil,
		request.Index,
		request.Total,
		request.UploadId,
		request.Key,
		nil,
	)

	if err != nil {
		logger.ErrorString("Minio", "NewMultipartUpload", err.Error())
		response.Error(c, err, "上传失败")
		return
	}

	var uploadStorage upload_storage.UploadStorage
	if request.Index == 1 {
		uploadStorage = upload_storage.UploadStorage{
			BaseModel: models.BaseModel{
				ID: snowflake.GetStringID(),
			},
			WorkspaceId: request.WorkspaceId,
			UserId:      &userId,
			Type:        request.Type,
			Key:         &key,
			UploadId:    &uploadId,
			UploadFile: extractor.UploadFile{
				Hash:      nil,
				Name:      request.Name,
				FileSize:  0,
				Extension: ext,
				MimeType:  &m,
				Used:      false,
				Path:      filename,
			},
		}
	} else if request.Index == request.Total {
		uploadStorage = upload_storage.GetBy("upload_id", uploadId)
	}

	if request.Index == request.Total && filename != "" {
		h := libstorage.Disk("minio").Hash(filename)
		uploadStorage.Hash = &h

		if h != "" {
			existing := upload_storage.GetBy("hash", h)
			if existing.ID != "" && existing.Path != "" {
				if existing.Path != filename {
					if core, ok := libstorage.Disk("minio").GetClient().(*minio.Core); ok && core != nil && core.Client != nil {
						_ = core.Client.RemoveObject(
							context.Background(),
							config.GetString("minio.bucket"),
							filename,
							minio.RemoveObjectOptions{},
						)
					}
				}

				uploadStorage.Path = existing.Path
				if existing.FileSize > 0 {
					uploadStorage.FileSize = existing.FileSize
				} else {
					uploadStorage.FileSize = libstorage.Disk("minio").Size(existing.Path)
				}
			} else {
				uploadStorage.Path = filename
				uploadStorage.FileSize = libstorage.Disk("minio").Size(filename)
			}
		} else {
			uploadStorage.Path = filename
			uploadStorage.FileSize = libstorage.Disk("minio").Size(filename)
		}
	}

	if uploadStorage.ID != "" {
		uploadStorage.Save()
	}

	result := gin.H{
		"key":       key,
		"upload_id": uploadId,
	}
	if filename != "" {
		result["storage"] = uploadStorage
	}

	response.Data(c, result)
}
