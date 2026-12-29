package migrations

import (
	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	migrate.AddDB("2026_12_29_000001_chat_file_count", func(db *gorm.DB) error {
		m := db.Migrator()
		if m.HasColumn(&file_policy.Policy{}, "ChatFileCount") {
			return nil
		}
		return m.AddColumn(&file_policy.Policy{}, "ChatFileCount")
	}, nil)
}
