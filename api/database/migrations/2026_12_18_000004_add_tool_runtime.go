package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/app/models/toolruntime"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	migrate.AddDB("2026_12_18_000004_add_tool_runtime", func(db *gorm.DB) error {
		return db.AutoMigrate(&toolruntime.Invocation{})
	}, func(m gorm.Migrator, _ *sql.DB) { m.DropTable(&toolruntime.Invocation{}) })
}
