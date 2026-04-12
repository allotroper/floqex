package migrations

import (
	"database/sql"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type Workspace struct {
		models.BaseModel

		Name string `gorm:"column:name;type:varchar(255);not null"`
		Type string `gorm:"column:type;type:varchar(255);not null"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&Workspace{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&Workspace{})
	}

	migrate.Add("2026_03_26_093112_create_workspaces_table", up, down)
}
