package harnessfile

import (
	"time"

	"github.com/allotroper/floqex/api/app/models"
)

// Version is append-only. The unique index arbitrates concurrent writes from
// the same base version. Index a digest to preserve case-sensitive path identity
// even on databases with case-insensitive string collations.
type Version struct {
	models.BaseModel
	WorkspaceID string    `gorm:"type:int8;not null;uniqueIndex:ux_harness_file_version,priority:1;uniqueIndex:ux_harness_file_operation,priority:1"`
	UserID      string    `gorm:"type:int8;not null;uniqueIndex:ux_harness_file_version,priority:2;uniqueIndex:ux_harness_file_operation,priority:2"`
	RunID       string    `gorm:"type:int8;not null;uniqueIndex:ux_harness_file_version,priority:3;uniqueIndex:ux_harness_file_operation,priority:3"`
	OperationID *string   `gorm:"type:int8;uniqueIndex:ux_harness_file_operation,priority:4"`
	PathHash    string    `gorm:"size:64;not null;uniqueIndex:ux_harness_file_version,priority:4"`
	Version     int64     `gorm:"not null;uniqueIndex:ux_harness_file_version,priority:5"`
	Path        string    `gorm:"type:text;not null"`
	ObjectID    string    `gorm:"size:64;not null" json:"-"`
	SHA256      string    `gorm:"column:sha256;size:64;not null"`
	Size        int64     `gorm:"not null"`
	CreatedAt   time.Time `gorm:"not null"`
}

func (Version) TableName() string { return "harness_file_versions" }
