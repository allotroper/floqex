package migrations

import (
	"database/sql"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type CoreDatasetCollection struct {
		models.BaseModel

		Model    string `gorm:"column:model;type:varchar(255);not null;index:idx_core_dataset_collections_model_provider"`
		Provider string `gorm:"column:provider;type:varchar(255);not null;index:idx_core_dataset_collections_model_provider"`

		Type string `gorm:"column:type;type:varchar(64);not null"`

		Name string `gorm:"column:name;type:varchar(64);not null"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&CoreDatasetCollection{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&CoreDatasetCollection{})
	}

	migrate.Add("2026_03_29_095318_create_core_dataset_collections_table", up, down)
}
