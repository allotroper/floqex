package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type CoreApp struct {
		models.BaseModel

		WorkspaceId string  `gorm:"column:workspace_id;type:int8;not null;index"`
		UserId      *string `gorm:"column:user_id;type:int8;nullable;index"`
		Name        string  `gorm:"column:name;type:varchar(255);not null"`
		Description string  `gorm:"column:description;type:text;not null;default:''"`
		Mode        string  `gorm:"column:mode;type:varchar(255);not null;"`
		WorkflowId  *string `gorm:"column:workflow_id;type:int8;nullable"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&CoreApp{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&CoreApp{})
	}

	migrate.Add("2026_03_26_183721_create_core_apps_table", up, down)
}
