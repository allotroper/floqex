package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	// Existing hashes are multipart ETags. Leave the digest empty until
	// the corresponding object has been read and verified.
	type UploadStorage struct {
		WorkspaceID   string  `gorm:"index:idx_upload_content,priority:1"`
		UserID        string  `gorm:"index:idx_upload_content,priority:2"`
		FileSize      int64   `gorm:"index:idx_upload_content,priority:3"`
		ContentSHA256 *string `gorm:"column:content_sha256;size:64;index:idx_upload_content,priority:4"`
	}
	migrate.AddDB("2026_12_16_000002_add_upload_digest", func(db *gorm.DB) error {
		m := db.Migrator()
		if !m.HasColumn(&UploadStorage{}, "ContentSHA256") {
			if err := m.AddColumn(&UploadStorage{}, "ContentSHA256"); err != nil {
				return err
			}
		}
		if !m.HasIndex(&UploadStorage{}, "idx_upload_content") {
			return m.CreateIndex(&UploadStorage{}, "idx_upload_content")
		}
		return nil
	}, func(m gorm.Migrator, _ *sql.DB) {
		m.DropIndex(&UploadStorage{}, "idx_upload_content")
		m.DropColumn(&UploadStorage{}, "ContentSHA256")
	})
}
