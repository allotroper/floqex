package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	migrate.AddDB("2026_12_21_000002_add_api_key_all_apps", func(db *gorm.DB) error {
		m := db.Migrator()
		if m.HasColumn(&apikey.Key{}, "AllApps") {
			return nil
		}
		// Existing rows keep their allowlists, including empty ones.
		return m.AddColumn(&apikey.Key{}, "AllApps")
	}, func(m gorm.Migrator, _ *sql.DB) {
		m.DropColumn(&apikey.Key{}, "AllApps")
	})
}
