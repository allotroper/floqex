package migrations

import (
	"database/sql"
	"encoding/json"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type CoreProvider struct {
		models.BaseModel

		WorkspaceId  string          `gorm:"column:workspace_id;type:int8;not null;index:idx_core_model_providers_workspace_id_and_provide_name"`
		ProviderName string          `gorm:"column:provider_name;type:varchar(255);not null;index:idx_core_model_providers_workspace_id_and_provide_name"`
		Remark       string          `gorm:"column:remark;type:varchar(255);not null"`
		SecretConfig json.RawMessage `gorm:"column:secret_config;type:json;not null"`

		IsAvailable bool `gorm:"column:is_available;type:bool;not null"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&CoreProvider{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&CoreProvider{})
	}

	migrate.Add("2026_03_29_191205_create_core_providers_table", up, down)
}
