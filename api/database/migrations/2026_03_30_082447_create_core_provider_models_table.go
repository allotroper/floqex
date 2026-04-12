package migrations

import (
	"database/sql"
	"encoding/json"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type CoreProviderModel struct {
		models.BaseModel

		ProviderId string `gorm:"column:provider_id;type:int8;not null;index:idx_core_model_providers_model_name_and_model_type"`
		ModelName  string `gorm:"column:model_name;type:varchar(255);not null;index:idx_core_model_providers_model_name_and_model_type"`
		ModelType  string `gorm:"column:model_type;type:varchar(255);not null;index:idx_core_model_providers_model_name_and_model_type"`

		Configs json.RawMessage `gorm:"column:configs;type:json;not null;default:'{}'"`

		IsAvailable bool `gorm:"column:is_available;type:bool;not null"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&CoreProviderModel{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&CoreProviderModel{})
	}

	migrate.Add("2026_03_30_082447_create_core_provider_models_table", up, down)
}
