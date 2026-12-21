package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/library/migrate"
	"github.com/allotroper/floqex/api/library/site"
	"gorm.io/gorm"
)

func init() {
	migrate.AddDB("2026_12_20_000002_add_api_server", func(db *gorm.DB) error {
		// Fresh installations already have both columns from recordOrigin.
		m := db.Migrator()
		for _, field := range []string{"ServerURL", "APIPrefix"} {
			if !m.HasColumn(&site.Settings{}, field) {
				if err := m.AddColumn(&site.Settings{}, field); err != nil {
					return err
				}
			}
		}
		return nil
	}, func(m gorm.Migrator, _ *sql.DB) {
		m.DropColumn(&site.Settings{}, "APIPrefix")
		m.DropColumn(&site.Settings{}, "ServerURL")
	})
}
