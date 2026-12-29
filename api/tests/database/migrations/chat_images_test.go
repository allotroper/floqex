package migrations_test

import (
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/app/services/filepolicy"
	"github.com/allotroper/floqex/api/database/migrations"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestChatImagePolicyUpgrade(t *testing.T) {
	migrations.Initialize()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetMaxOpenConns(1)
	m := migrate.Migrator{Folder: "../../../database/migrations", DB: db, Migrator: db.Migrator()}
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
	// Upgrade an existing image-only schema. The first migration also runs
	// against the current model on a fresh installation, so remove both new
	// columns to exercise the incremental path.
	original := attachment.File{ID: "80", FileID: "original", Kind: "image", WorkspaceID: "10", AppID: "30", ActorID: "20", Origin: "plaza", ActorKind: "user", Status: attachment.Bound, SizeBytes: 123, ExpiresAt: time.Now().UTC().Add(time.Hour)}
	original.SHA256, original.ObjectKey = "existing-image-digest", "test-object"
	if err := db.Create(&original).Error; err != nil {
		t.Fatal(err)
	}
	const replay = "DELETE FROM migrations WHERE migration='2026_12_24_000002_add_chat_image_policy'"
	const replayCount = "DELETE FROM migrations WHERE migration='2026_12_29_000001_chat_file_count'"
	for _, q := range []string{
		"ALTER TABLE file_upload_policies DROP COLUMN chat_file_count", replayCount,
		"ALTER TABLE file_upload_policies DROP COLUMN chat_file_max_mb",
		"ALTER TABLE file_upload_policies DROP COLUMN chat_file_total_mb",
		"DELETE FROM migrations WHERE migration='2026_12_24_000005_chat_file_limits'",
		"DROP INDEX ix_chat_object",
		"CREATE UNIQUE INDEX idx_chat_attachments_object_key ON chat_attachments(object_key)",
		"DROP INDEX ix_chat_content",
		"ALTER TABLE chat_attachments DROP COLUMN content_sha256",
		"DELETE FROM migrations WHERE migration='2026_12_24_000004_deduplicate_chat_attachments'",
		"ALTER TABLE chat_attachments DROP COLUMN name",
		"ALTER TABLE chat_attachments DROP COLUMN text_bytes",
		"DELETE FROM migrations WHERE migration='2026_12_24_000003_add_chat_documents'",
		"UPDATE file_upload_policies SET revision=8, chat_image_retention_days=45 WHERE scope='system'",
		"ALTER TABLE file_upload_policies DROP COLUMN chat_images_enabled",
		"ALTER TABLE file_upload_policies DROP COLUMN chat_images_workspaces", replay,
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("APPENV_CHAT_IMAGES_ENABLED", "true")
	t.Setenv("APPENV_CHAT_IMAGES_WORKSPACES", "42")
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
	var restored attachment.File
	if err := db.Where("file_id=?", original.FileID).First(&restored).Error; err != nil || restored.Name != "" || restored.TextBytes != 0 || restored.Kind != "image" || restored.Status != original.Status || restored.SizeBytes != original.SizeBytes || !restored.ExpiresAt.Equal(original.ExpiresAt) {
		t.Fatal("image changed during the document migration", err)
	}
	if err := db.Model(&restored).Updates(map[string]any{"name": "", "text_bytes": 0}).Error; err != nil {
		t.Fatal(err)
	}
	if restored.ContentSHA256 != original.SHA256 || restored.ObjectKey != original.ObjectKey || !db.Migrator().HasIndex(&restored, "ix_chat_content") {
		t.Fatal("image digest or object key lost during upgrade")
	}
	alias := restored
	alias.ID, alias.FileID = "81", "another"
	if err := db.Create(&alias).Error; err != nil {
		t.Fatal("upgraded schema still forbids independent handles for one object", err)
	}
	current, err := filepolicy.System(db)
	if err != nil || current.FileLimits == nil || current.FileLimits.MaxBytes != 20<<20 || current.FileLimits.MaxTotalBytes != 50<<20 || current.FileLimits.MaxFiles != 4 || current.ChatImageRetentionDays != 45 || current.Revision != 8 || current.ChatImagesSource != "environment" || !current.AllowsImages("42") || current.AllowsImages("43") {
		t.Fatal("old policy lost", err)
	}
	current.ChatImagesEnabled = new(false)
	current.ChatImagesWorkspaces = []string{}
	current.FileLimits.MaxFiles = 8
	if _, err := filepolicy.SaveSystem(db, current); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(replay).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(replayCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
	saved, err := filepolicy.System(db)
	if err != nil || saved.Revision != 9 || saved.ChatImageRetentionDays != 45 || saved.ChatImagesSource != "admin" || saved.AllowsImages("42") || saved.FileLimits == nil || saved.FileLimits.MaxFiles != 8 {
		t.Fatal("migration overwrote settings", err)
	}
}
