package migrations

import (
	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	migrate.AddDB("2026_12_24_000002_add_chat_image_policy", func(db *gorm.DB) error {
		m := db.Migrator()
		for _, field := range []string{"ChatImagesEnabled", "ChatImagesWorkspaces"} {
			if !m.HasColumn(&file_policy.Policy{}, field) {
				if err := m.AddColumn(&file_policy.Policy{}, field); err != nil {
					return err
				}
			}
		}
		return nil
	}, nil)
}
