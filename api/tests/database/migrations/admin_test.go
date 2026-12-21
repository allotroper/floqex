package migrations_test

import (
	"testing"

	"github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	"github.com/allotroper/floqex/api/app/models/upload_storage"
	"github.com/allotroper/floqex/api/database/migrations"
	"github.com/allotroper/floqex/api/library/migrate"
	"github.com/allotroper/floqex/api/library/site"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestInstallOriginAndRepeatMigration(t *testing.T) {
	migrations.Initialize()
	for _, scenario := range []string{"fresh", "empty-legacy", "legacy"} {
		t.Run(scenario, func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
			if err != nil {
				t.Fatal(err)
			}
			conn, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			conn.SetMaxOpenConns(1)
			want := "fresh"
			if scenario != "fresh" {
				want = "upgrade"
				if err := db.Exec("CREATE TABLE users (id int8 PRIMARY KEY, name varchar(255) NOT NULL, email varchar(255) UNIQUE, password varchar(255), created_at datetime, updated_at datetime)").Error; err != nil {
					t.Fatal(err)
				}
				if scenario == "legacy" {
					if err := db.Exec("INSERT INTO users(id,name,email,password) VALUES (42,'test','legacy@example.org','preserved')").Error; err != nil {
						t.Fatal(err)
					}
				}
			}
			m := migrate.Migrator{Folder: "../../../database/migrations", DB: db, Migrator: db.Migrator()}
			for pass := range 2 {
				if err := m.Up(); err != nil {
					t.Fatal(err)
				}
				if !db.Migrator().HasColumn(&apikey.Key{}, "AppIDs") || !db.Migrator().HasColumn(&apikey.Key{}, "AllApps") ||
					!db.Migrator().HasColumn(&apikey.Key{}, "AppScopes") || !db.Migrator().HasColumn(&apikey.Key{}, "SecretCiphertext") ||
					!db.Migrator().HasIndex(&apikey.Key{}, "ux_api_keys_digest") {
					t.Fatalf("missing API key columns or digest index on migration pass %d", pass)
				}
				if !db.Migrator().HasIndex("api_workflow_requests", "ux_api_workflow_request") {
					t.Fatalf("missing workflow request deduplication index on migration pass %d", pass)
				}
				if !db.Migrator().HasColumn(&harness.Step{}, "Assignment") ||
					!db.Migrator().HasColumn(&harness.Step{}, "PublicText") ||
					!db.Migrator().HasColumn(&harness.Step{}, "PublicThinking") ||
					!db.Migrator().HasColumn(&plaza_chat_message.PlazaChatMessage{}, "RunID") {
					t.Fatalf("missing harness stream columns on migration pass %d", pass)
				}
				if !db.Migrator().HasColumn(&upload_storage.UploadStorage{}, "ContentSHA256") ||
					!db.Migrator().HasIndex(&upload_storage.UploadStorage{}, "idx_upload_content") {
					t.Fatal("missing scoped upload digest index or column")
				}
				var upload file_policy.Policy
				if err := db.Where("scope = ?", file_policy.System).Take(&upload).Error; err != nil || upload.MaxFileSizeMB != 20+pass || upload.ChunkSizeMB != 5 || !db.Migrator().HasColumn(&upload_storage.UploadStorage{}, "ArchivedAt") {
					t.Fatalf("upload policy missing or overwritten on migration pass %d: %v", pass, err)
				}
				if pass == 0 {
					if err := db.Model(&upload).Update("max_file_size_mb", 21).Error; err != nil {
						t.Fatal(err)
					}
				}
				s, err := site.Load(db)
				if err != nil {
					t.Fatal(err)
				}
				if s.InstallOrigin != want || (s.InitializedAt == nil) != (want == "fresh") ||
					!s.RegistrationEnabled || !s.EmailVerificationRequired || s.MailSource != "environment" || s.Revision != 1 {
					t.Fatalf("unexpected installation state for %s", scenario)
				}
				if s.ServerURL != "" || s.APIPrefix != "/api" || s.ExternalAPIBaseURL() != "" {
					t.Fatalf("unexpected server defaults for %s on pass %d", scenario, pass)
				}
			}
			if scenario == "legacy" {
				var count int64
				if err := db.Table("users").Where("id=42 AND password='preserved' AND disabled_at IS NULL AND session_version=0 AND NOT must_change_password").Count(&count).Error; err != nil || count != 1 {
					t.Fatalf("existing user not preserved: %v", err)
				}
			}
		})
	}
}

func TestServerSettingsUpgrade(t *testing.T) {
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
	// Recreate an initialized installation whose original settings migration
	// has already run. Only the additive migration can supply the two columns.
	for _, q := range []string{
		"ALTER TABLE system_settings DROP COLUMN server_url",
		"ALTER TABLE system_settings DROP COLUMN api_prefix",
		"DELETE FROM migrations WHERE migration='2026_12_20_000002_add_api_server'",
		"UPDATE system_settings SET initialized_at=CURRENT_TIMESTAMP, revision=8, registration_enabled=false, mail_source='disabled' WHERE id=1",
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	for pass := range 2 {
		if err := m.Up(); err != nil {
			t.Fatal(err)
		}
		s, err := site.Load(db)
		if err != nil || s.InitializedAt == nil || s.Revision != 8 || s.RegistrationEnabled || s.MailSource != "disabled" {
			t.Fatalf("lost existing installation state on pass %d: %v", pass, err)
		}
		if pass == 0 {
			if s.ServerURL != "" || s.APIPrefix != "/api" {
				t.Fatal("missing automatic server defaults")
			}
			if err := db.Model(&s).Updates(map[string]any{"server_url": "https://example.com", "api_prefix": "/gw/api"}).Error; err != nil {
				t.Fatal(err)
			}
			// Simulate restoring a migration ledger from before the columns were added.
			if err := db.Exec("DELETE FROM migrations WHERE migration='2026_12_20_000002_add_api_server'").Error; err != nil {
				t.Fatal(err)
			}
		} else if s.ExternalAPIBaseURL() != "https://example.com/gw/api/v1/external" {
			t.Fatal("repeated migration overwrote the configured address")
		}
	}
}
