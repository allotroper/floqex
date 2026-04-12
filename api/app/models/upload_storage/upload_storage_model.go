package upload_storage

import (
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/extractor"
)

type UploadStorage struct {
	models.BaseModel

	WorkspaceId string  `json:"-"`
	UserId      *string `json:"-"`
	Type        string  `json:"-"`
	Key         *string `json:"key"`
	UploadId    *string `json:"upload_id"`

	extractor.UploadFile

	models.CommonTimestampsField
}

func (uploadStorage *UploadStorage) Create() {
	database.DB.Create(&uploadStorage)
}

func (uploadStorage *UploadStorage) Save() (rowsAffected int64) {
	result := database.DB.Save(&uploadStorage)
	return result.RowsAffected
}

func (uploadStorage *UploadStorage) Delete() (rowsAffected int64) {
	result := database.DB.Delete(&uploadStorage)
	return result.RowsAffected
}
