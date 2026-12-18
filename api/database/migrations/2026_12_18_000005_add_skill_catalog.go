package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/app/models/skills"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	migrate.AddDB("2026_12_18_000005_add_skill_catalog", func(db *gorm.DB) error {
		return db.AutoMigrate(&skills.Skill{}, &skills.Version{})
	}, func(m gorm.Migrator, _ *sql.DB) {
		m.DropTable(&skills.Version{}, &skills.Skill{})
	})
}
