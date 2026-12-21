package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	migrate.AddDB("2026_12_21_000004_add_api_key_ciphertext", func(db *gorm.DB) error {
		m := db.Migrator()
		if m.HasColumn(&apikey.Key{}, "SecretCiphertext") {
			return nil
		}
		// Existing keys keep working by digest and have no recoverable secret.
		return m.AddColumn(&apikey.Key{}, "SecretCiphertext")
	}, func(m gorm.Migrator, _ *sql.DB) {
		m.DropColumn(&apikey.Key{}, "SecretCiphertext")
	})
}
