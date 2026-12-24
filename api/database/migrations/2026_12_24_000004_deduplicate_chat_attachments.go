package migrations

import (
	"github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	// Keep all old handles and objects. Never reinstate uniqueness on rollback:
	// a shared object can already be in use by independently expiring messages.
	migrate.AddDB("2026_12_24_000004_deduplicate_chat_attachments", func(db *gorm.DB) error {
		m, file := db.Migrator(), &attachment.File{}
		if !m.HasColumn(file, "ContentSHA256") {
			if err := m.AddColumn(file, "ContentSHA256"); err != nil {
				return err
			}
		}
		// For documents the old checksum covers the envelope, not the original.
		if err := db.Model(file).Where("kind = 'image' AND content_sha256 = ''").
			UpdateColumn("content_sha256", gorm.Expr("sha256")).Error; err != nil {
			return err
		}
		for _, index := range []string{"ix_chat_object", "ix_chat_content"} {
			if !m.HasIndex(file, index) {
				if err := m.CreateIndex(file, index); err != nil {
					return err
				}
			}
		}
		const oldIndex = "idx_chat_attachments_object_key"
		if m.HasIndex(file, oldIndex) {
			return m.DropIndex(file, oldIndex)
		}
		return nil
	}, nil)
}
