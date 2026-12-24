package migrations

import (
	"github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	// Keep accepted document metadata available for cleanup after rollback.
	migrate.AddDB("2026_12_24_000003_add_chat_documents", func(db *gorm.DB) error {
		m := db.Migrator()
		for _, field := range []string{"Name", "TextBytes"} {
			if !m.HasColumn(&attachment.File{}, field) {
				if err := m.AddColumn(&attachment.File{}, field); err != nil {
					return err
				}
			}
		}
		return nil
	}, nil)
}
