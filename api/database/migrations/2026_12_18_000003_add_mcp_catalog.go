package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/app/models/mcp"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	tables := []any{&mcp.Connection{}, &mcp.Credential{}, &mcp.Tool{}, &mcp.ToolVersion{}}
	migrate.AddDB("2026_12_18_000003_add_mcp_catalog", func(db *gorm.DB) error {
		return db.AutoMigrate(tables...)
	}, func(m gorm.Migrator, _ *sql.DB) {
		for i := len(tables) - 1; i >= 0; i-- {
			m.DropTable(tables[i])
		}
	})
}
