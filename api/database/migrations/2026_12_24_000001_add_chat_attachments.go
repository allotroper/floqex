package migrations

import (
	"github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	// Preserve private object ownership and cleanup information on rollback.
	migrate.AddDB("2026_12_24_000001_add_chat_attachments", func(db *gorm.DB) error {
		if err := db.AutoMigrate(&attachment.File{}, &attachment.Ref{}, &attachment.Import{}); err != nil {
			return err
		}
		m := db.Migrator()
		if !m.HasColumn(&file_policy.Policy{}, "ChatImageRetentionDays") {
			return m.AddColumn(&file_policy.Policy{}, "ChatImageRetentionDays")
		}
		return nil
	}, nil)
}
