package migrations

import (
	"fmt"

	"github.com/allotroper/floqex/api/app/models/skills"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	// This restores the schema of 000005. Rolling it back must not discard
	// drafts or release metadata written since the upgrade.
	migrate.AddDB("2026_12_18_000007_upgrade_skill_catalog", upgradeSkillCatalog, nil)
}

func upgradeSkillCatalog(db *gorm.DB) error {
	m := db.Migrator()
	// Some development databases applied 000005 with inline documents.
	// Never discard content or invent metadata for a missing private object.
	var obsolete []string
	for _, c := range []struct{ table, column string }{
		{"skills", "draft"},
		{"skill_versions", "document"},
	} {
		if !m.HasColumn(c.table, c.column) {
			continue
		}
		// Exclude concurrent writes between the emptiness check and the DDL.
		if db.Dialector.Name() == "postgres" {
			if err := db.Exec("LOCK TABLE " + c.table + " IN ACCESS EXCLUSIVE MODE").Error; err != nil {
				return err
			}
		}
		var count int64
		if err := db.Table(c.table).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return fmt.Errorf("legacy %s.%s contains data: migrate inline skill content before upgrading", c.table, c.column)
		}
		obsolete = append(obsolete, "ALTER TABLE "+c.table+" DROP COLUMN "+c.column)
	}

	// Intermediate catalogs already use private objects but predate tool
	// dependencies. An empty dependency list must be encoded as JSON.
	for _, c := range []struct{ table, column, definition string }{
		{"skills", "archived", "BOOLEAN NOT NULL DEFAULT FALSE"},
		{"skills", "draft_required_tool_ids", "TEXT NOT NULL DEFAULT ('[]')"},
		{"skill_versions", "required_tool_ids", "TEXT NOT NULL DEFAULT ('[]')"},
	} {
		if !m.HasColumn(c.table, c.column) {
			if err := db.Exec("ALTER TABLE " + c.table + " ADD COLUMN " + c.column + " " + c.definition).Error; err != nil {
				return err
			}
		}
	}
	if len(obsolete) == 0 {
		return nil
	}
	if err := db.AutoMigrate(&skills.Skill{}, &skills.Version{}); err != nil {
		return err
	}
	// Both obsolete columns are NOT NULL without a default and would
	// otherwise prevent all new drafts and releases.
	for _, stmt := range obsolete {
		if err := db.Exec(stmt).Error; err != nil {
			return err
		}
	}
	return nil
}
