package migrations

import (
	"database/sql"
	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/models/toolruntime"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	migrate.AddDB("2026_12_18_000006_add_skill_grants", func(db *gorm.DB) error {
		return db.AutoMigrate(&harness.SkillGrant{}, &harness.ScriptGrant{}, &toolruntime.Invocation{})
	}, func(m gorm.Migrator, _ *sql.DB) {
		m.DropTable(&harness.ScriptGrant{}, &harness.SkillGrant{})
		for _, field := range []string{"SkillPath", "SkillScope", "Remember"} {
			m.DropColumn(&toolruntime.Invocation{}, field)
		}
	})
}
