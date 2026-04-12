package migrations

import (
	"database/sql"
	"encoding/json"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type CoreDataset struct {
		models.BaseModel

		WorkspaceId     string           `gorm:"column:workspace_id;index;type:int8;not null"`
		UserId          string           `gorm:"column:user_id;type:int8;not null"`
		Name            string           `gorm:"column:name;type:varchar(255);not null"`
		Description     string           `gorm:"column:description;type:varchar(255);not null;default:''"`
		Provider        string           `gorm:"column:provider;type:varchar(255);not null"`
		Model           *string          `gorm:"column:model;type:varchar(255);nullable"`
		Source          string           `gorm:"column:source;type:varchar(255);not null"`
		IndexingMethod  string           `gorm:"column:indexing_method;type:varchar(255);not null"`
		RetrievalMethod *json.RawMessage `gorm:"column:retrieval_method;type:json;nullable"`
		CollectionId    *string          `gorm:"column:collection_id;type:int8;nullable"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&CoreDataset{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&CoreDataset{})
	}

	migrate.Add("2026_03_27_205417_create_core_datasets_table", up, down)
}
