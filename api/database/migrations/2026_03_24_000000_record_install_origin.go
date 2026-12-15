package migrations

import (
	"database/sql"
	"slices"
	"time"

	"github.com/allotroper/floqex/api/library/migrate"
	"github.com/allotroper/floqex/api/library/site"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// This must sort before create_users_table. Count schema history, never users:
// even a deployment with no current users must stay available after upgrade.
func init() {
	migrate.AddDB("2026_03_24_000000_record_install_origin", recordOrigin, func(m gorm.Migrator, _ *sql.DB) {
		m.DropTable(&site.Settings{})
	})
}

func recordOrigin(db *gorm.DB) error {
	tables, err := db.Migrator().GetTables()
	if err != nil {
		return err
	}
	var previous int64
	if err := db.Model(&migrate.Migration{}).Where("migration = ?", "2026_03_25_084623_create_users_table").Count(&previous).Error; err != nil {
		return err
	}
	if err := db.AutoMigrate(&site.Settings{}); err != nil {
		return err
	}
	s := site.Settings{ID: 1, Revision: 1, InstallOrigin: "fresh", MailSource: "environment",
		RegistrationEnabled: true, EmailVerificationRequired: true}
	if previous != 0 || slices.Contains(tables, "users") {
		now := time.Now()
		s.InstallOrigin, s.InitializedAt = "upgrade", &now
	}
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&s).Error
}
