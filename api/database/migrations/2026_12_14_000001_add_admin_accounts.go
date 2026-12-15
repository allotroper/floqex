package migrations

import (
	"database/sql"
	"time"

	"github.com/allotroper/floqex/api/library/migrate"
	"github.com/allotroper/floqex/api/library/site"
	"gorm.io/gorm"
)

func init() {
	// Add only these columns. Do not reconcile existing user or workspace data.
	type User struct {
		DisabledAt         *time.Time
		MustChangePassword bool  `gorm:"not null;default:false"`
		SessionVersion     int64 `gorm:"not null;default:0"`
	}
	columns := []string{"DisabledAt", "MustChangePassword", "SessionVersion"}
	migrate.AddDB("2026_12_14_000001_add_admin_accounts", func(db *gorm.DB) error {
		m := db.Migrator()
		for _, field := range columns {
			if !m.HasColumn(&User{}, field) {
				if err := m.AddColumn(&User{}, field); err != nil {
					return err
				}
			}
		}
		return db.AutoMigrate(&site.AdminAccount{}, &site.AdminSession{})
	}, func(m gorm.Migrator, _ *sql.DB) {
		m.DropTable(&site.AdminSession{}, &site.AdminAccount{})
		for _, field := range columns {
			m.DropColumn(&User{}, field)
		}
	})
}
