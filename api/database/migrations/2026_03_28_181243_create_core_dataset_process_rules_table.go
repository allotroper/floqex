package migrations

import (
	"database/sql"
	"encoding/json"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type CoreDatasetProcessRule struct {
		models.BaseModel

		DatasetId string           `gorm:"column:dataset_id;type:int8;not null"`
		Mode      string           `gorm:"column:mode;type:varchar(255);not null;default:'automatic'"`
		Rules     *json.RawMessage `gorm:"column:rules;type:json;nullable"`

		UserId string `gorm:"column:user_id;type:int8;not null"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&CoreDatasetProcessRule{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&CoreDatasetProcessRule{})
	}

	migrate.Add("2026_03_28_181243_create_core_dataset_process_rules_table", up, down)
}
