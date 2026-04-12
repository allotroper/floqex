package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type CoreAppMemoryConfig struct {
		models.BaseModel

		WorkspaceId              string `gorm:"column:workspace_id;type:int8;not null;index"`
		AppId                    string `gorm:"column:app_id;type:int8;not null;uniqueIndex:idx_core_app_memory_configs_app"`
		EmbeddingProviderId      string `gorm:"column:embedding_provider_id;type:int8;not null"`
		EmbeddingProviderModelId string `gorm:"column:embedding_provider_model_id;type:int8;not null"`
		EmbeddingModelName       string `gorm:"column:embedding_model_name;type:varchar(255);not null;default:''"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&CoreAppMemoryConfig{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&CoreAppMemoryConfig{})
	}

	migrate.Add("2026_04_06_134615_create_core_app_memory_configs_table", up, down)
}
