package migrations

import (
	"database/sql"
	"encoding/json"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type CoreAppWorkflow struct {
		models.BaseModel

		WorkspaceId string           `gorm:"column:workspace_id;type:int8;not null;index:idx_core_app_workflows_workspace_id_and_app_id"`
		AppId       string           `gorm:"column:app_id;type:int8;not null;index:idx_core_app_workflows_workspace_id_and_app_id"`
		Type        string           `gorm:"column:type;type:varchar(255);not null"`
		Graph       *json.RawMessage `gorm:"column:graph;type:json;nullable"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&CoreAppWorkflow{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&CoreAppWorkflow{})
	}

	migrate.Add("2026_03_29_143827_create_core_app_workflows_table", up, down)
}
