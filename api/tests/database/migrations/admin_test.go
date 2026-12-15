package migrations_test

import (
	"testing"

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
			for range 2 {
				if err := m.Up(); err != nil {
					t.Fatal(err)
				}
				s, err := site.Load(db)
				if err != nil {
					t.Fatal(err)
				}
				if s.InstallOrigin != want || (s.InitializedAt == nil) != (want == "fresh") ||
					!s.RegistrationEnabled || !s.EmailVerificationRequired || s.MailSource != "environment" || s.Revision != 1 {
					t.Fatalf("unexpected installation state for %s", scenario)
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
