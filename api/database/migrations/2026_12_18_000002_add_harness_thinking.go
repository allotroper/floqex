package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	migrate.AddDB("2026_12_18_000002_add_harness_thinking", func(db *gorm.DB) error {
		m := db.Migrator()
		if m.HasColumn(&harness.Step{}, "PublicThinking") {
			return nil
		}
		return m.AddColumn(&harness.Step{}, "PublicThinking")
	}, func(m gorm.Migrator, _ *sql.DB) {
		m.DropColumn(&harness.Step{}, "PublicThinking")
	})
}
