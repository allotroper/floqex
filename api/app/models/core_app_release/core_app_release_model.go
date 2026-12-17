package core_app_release

import (
	"encoding/json"
	"time"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"

	"gorm.io/gorm"
)

type CoreAppRelease struct {
	models.BaseModel

	WorkspaceId string  `json:"workspace_id"`
	AppId       string  `json:"app_id"`
	Mode        string  `json:"mode"`
	VersionID   *string `gorm:"type:int8" json:"version_id,omitempty"`
	Enabled     bool    `gorm:"not null;default:true" json:"-"`

	OverrideConfigs *json.RawMessage `json:"override_configs,omitempty"`

	LastReleaseAt *time.Time `json:"last_release_at,omitempty"`

	models.CommonTimestampsField
}

func (CoreAppRelease) TableName() string {
	return "core_app_releases"
}

func (m *CoreAppRelease) Create() *gorm.DB {
	return database.DB.Create(m)
}

func (m *CoreAppRelease) Save() *gorm.DB {
	return database.DB.Save(m)
}

func (m *CoreAppRelease) Delete() *gorm.DB {
	return database.DB.Delete(m)
}
