package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	migrate.AddDB("2026_12_21_000003_add_api_key_app_scopes", func(db *gorm.DB) error {
		m := db.Migrator()
		if m.HasColumn(&apikey.Key{}, "AppScopes") {
			return nil
		}
		// NULL preserves the existing global or allowlist grant.
		return m.AddColumn(&apikey.Key{}, "AppScopes")
	}, func(m gorm.Migrator, _ *sql.DB) {
		m.DropColumn(&apikey.Key{}, "AppScopes")
	})
}
