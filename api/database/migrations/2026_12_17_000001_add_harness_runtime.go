package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	tables := []any{&harness.Run{}, &harness.Step{}, &harness.Attempt{}, &harness.Operation{},
		&harness.Checkpoint{}, &harness.Event{}, &harness.Outbox{}}
	migrate.AddDB("2026_12_17_000001_add_harness_runtime", func(db *gorm.DB) error {
		return db.AutoMigrate(tables...)
	}, func(m gorm.Migrator, _ *sql.DB) {
		for i := len(tables) - 1; i >= 0; i-- {
			m.DropTable(tables[i])
		}
	})
}
