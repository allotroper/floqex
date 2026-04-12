package migrations

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type CoreAppRelease struct {
		models.BaseModel

		WorkspaceId string `gorm:"column:workspace_id;type:int8;not null;index"`
		AppId       string `gorm:"column:app_id;type:int8;not null;uniqueIndex:idx_core_app_releases_app"`

		Mode string `gorm:"column:mode;type:varchar(255);not null"`

		OverrideConfigs *json.RawMessage `gorm:"column:override_configs;type:jsonb;nullable"`

		LastReleaseAt *time.Time `gorm:"column:last_release_at;nullable;index"`

		Enabled bool `gorm:"column:enabled;not null;default:true;index"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&CoreAppRelease{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&CoreAppRelease{})
	}

	migrate.Add("2026_04_09_112941_create_core_app_releases_table", up, down)
}
