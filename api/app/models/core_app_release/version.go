package core_app_release

import (
	"github.com/allotroper/floqex/api/app/models"
	"time"
)

// Version is append-only. Legacy workflows keep the original inline
// override_configs while each new release also gets a stable version ID.
type Version struct {
	models.BaseModel
	WorkspaceID   string `gorm:"type:int8;not null;uniqueIndex:ux_app_version_revision"`
	AppID         string `gorm:"type:int8;not null;uniqueIndex:ux_app_version_revision"`
	DraftRevision *int64 `gorm:"uniqueIndex:ux_app_version_revision"`
	Mode          string `gorm:"size:32;not null"`
	Snapshot      string `gorm:"type:text;not null" json:"-"`
	CreatedAt     time.Time
}

func (Version) TableName() string { return "core_app_versions" }
