package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/app/models/harnessfile"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	migrate.AddDB("2026_12_17_000002_add_harness_files", func(db *gorm.DB) error {
		return db.AutoMigrate(&harnessfile.Version{})
	}, func(m gorm.Migrator, _ *sql.DB) {
		m.DropTable(&harnessfile.Version{})
	})
}
