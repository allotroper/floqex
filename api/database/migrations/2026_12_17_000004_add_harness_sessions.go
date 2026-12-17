package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	migrate.AddDB("2026_12_17_000004_add_harness_sessions", func(db *gorm.DB) error {
		return db.AutoMigrate(&harness.Run{}, &harness.AgentSession{}, &harness.Command{})
	}, func(m gorm.Migrator, _ *sql.DB) {
		m.DropTable(&harness.Command{}, &harness.AgentSession{})
	})
}
