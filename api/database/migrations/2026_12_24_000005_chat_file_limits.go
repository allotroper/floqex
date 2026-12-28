package migrations

import (
	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	migrate.AddDB("2026_12_24_000005_chat_file_limits", func(db *gorm.DB) error {
		m := db.Migrator()
		for _, field := range []string{"ChatFileMaxMB", "ChatFileTotalMB"} {
			if !m.HasColumn(&file_policy.Policy{}, field) {
				if err := m.AddColumn(&file_policy.Policy{}, field); err != nil {
					return err
				}
			}
		}
		return nil
	}, nil)
}
