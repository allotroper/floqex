package upload_storage

import (
	"time"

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

	ArchivedAt *time.Time `json:"-"`
	// Before completion this is an optional claim. Only completed uploads
	// have a server-verified digest. Hash remains the storage provider's ETag.
	ContentSHA256 *string `gorm:"column:content_sha256;size:64" json:"-"`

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
