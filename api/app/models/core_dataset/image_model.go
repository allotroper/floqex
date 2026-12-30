package core_dataset

import (
	"time"

	"github.com/allotroper/floqex/api/app/models"
)

type DatasetImage struct {
	models.BaseModel

	WorkspaceID string     `gorm:"type:int8;not null;index:idx_dataset_images_scope,priority:1" json:"-"`
	DatasetID   string     `gorm:"type:int8;not null;index:idx_dataset_images_scope,priority:2" json:"dataset_id"`
	UploadID    string     `gorm:"type:int8;not null;index" json:"upload_id"`
	Name        string     `gorm:"not null" json:"name"`
	MIMEType    string     `gorm:"column:mime_type;not null" json:"mime_type"`
	SizeBytes   int64      `gorm:"not null" json:"size_bytes"`
	Enabled     bool       `gorm:"not null" json:"enabled"`
	Status      string     `gorm:"not null" json:"status"`
	Error       string     `gorm:"not null;default:''" json:"error,omitempty"`
	Version     int64      `gorm:"not null" json:"-"`
	Digest      string     `gorm:"not null" json:"-"`
	DeletedAt   *time.Time `json:"-"`

	models.CommonTimestampsField
}

func (DatasetImage) TableName() string { return "core_dataset_images" }

// ImageIndexJob is a durable outbox entry. It stores identifiers only, without
// image bytes or model credentials.
type ImageIndexJob struct {
	models.BaseModel

	Kind        string    `gorm:"not null;uniqueIndex:idx_dataset_image_jobs_target,priority:4"`
	WorkspaceID string    `gorm:"type:int8;not null"`
	DatasetID   string    `gorm:"type:int8;not null;uniqueIndex:idx_dataset_image_jobs_target,priority:1"`
	ImageID     string    `gorm:"not null;uniqueIndex:idx_dataset_image_jobs_target,priority:2"`
	Version     int64     `gorm:"not null;uniqueIndex:idx_dataset_image_jobs_target,priority:3"`
	AvailableAt time.Time `gorm:"not null;index"`
	LeaseUntil  *time.Time
	LeaseToken  string `gorm:"not null;default:''"`
	Attempts    int    `gorm:"not null;default:0"`
}

func (ImageIndexJob) TableName() string { return "core_dataset_image_index_jobs" }
