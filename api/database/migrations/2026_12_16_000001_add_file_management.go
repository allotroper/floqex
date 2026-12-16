package migrations

import (
	"database/sql"
	"time"

	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func init() {
	// Do not reconcile the existing multipart or storage columns on upgrade.
	type UploadStorage struct {
		WorkspaceId string     `gorm:"index:idx_upload_scope_archive,priority:1"`
		ArchivedAt  *time.Time `gorm:"index:idx_upload_scope_archive,priority:2"`
		ID          string     `gorm:"index:idx_upload_scope_archive,priority:3"`
	}
	migrate.AddDB("2026_12_16_000001_add_file_management", func(db *gorm.DB) error {
		m := db.Migrator()
		if !m.HasColumn(&UploadStorage{}, "ArchivedAt") {
			if err := m.AddColumn(&UploadStorage{}, "ArchivedAt"); err != nil {
				return err
			}
		}
		if !m.HasIndex(&UploadStorage{}, "idx_upload_scope_archive") {
			if err := m.CreateIndex(&UploadStorage{}, "idx_upload_scope_archive"); err != nil {
				return err
			}
		}
		if err := db.AutoMigrate(&file_policy.Policy{}); err != nil {
			return err
		}
		initial := file_policy.Default()
		return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&initial).Error
	}, func(m gorm.Migrator, _ *sql.DB) {
		m.DropIndex(&UploadStorage{}, "idx_upload_scope_archive")
		m.DropColumn(&UploadStorage{}, "ArchivedAt")
		m.DropTable(&file_policy.Policy{})
	})
}
