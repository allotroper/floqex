package skills_test

import (
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/services/skills"
	"github.com/allotroper/floqex/api/library/migrate"
	"github.com/gin-gonic/gin"
)

func TestSkillCatalogUpgrade(t *testing.T) {
	t.Run("inline", func(t *testing.T) {
		dialects(t, func(t *testing.T, f *fixture) {
			// Air had already recorded 000005 with two required text columns.
			m := previousCatalog(t, f,
				"ALTER TABLE skills ADD COLUMN draft TEXT NOT NULL",
				"ALTER TABLE skill_versions ADD COLUMN document TEXT NOT NULL",
				"ALTER TABLE skills DROP COLUMN draft_name",
				"ALTER TABLE skills DROP COLUMN draft_description",
				"ALTER TABLE skills DROP COLUMN draft_body",
				"ALTER TABLE skills DROP COLUMN draft_files",
				"ALTER TABLE skill_versions DROP COLUMN name",
				"ALTER TABLE skill_versions DROP COLUMN description",
				"ALTER TABLE skill_versions DROP COLUMN file_names",
				"ALTER TABLE skill_versions DROP COLUMN sha256",
				"ALTER TABLE skill_versions DROP COLUMN size",
			)
			for range 2 {
				if err := m.Up(); err != nil {
					t.Fatal(err)
				}
			}
			var catalog skills.Catalog
			f.request("21", "GET", "", nil, 200, &catalog)
			if len(catalog.Skills) != 2 {
				t.Fatal("missing built-in skills")
			}
			lifecycle(t, f)
		})
	})

	t.Run("preserve releases and drafts", func(t *testing.T) {
		dialects(t, func(t *testing.T, f *fixture) {
			var s skills.Skill
			draft := gin.H{"scope": "personal", "name": "example", "description": "test", "body": "published"}
			f.request("21", "POST", "", draft, 200, &s)
			path := "/" + s.ID
			f.request("21", "POST", path+"/publish", gin.H{"revision": 1}, 200, &s)
			delete(draft, "scope")
			draft["body"], draft["revision"], draft["files"] = "draft", 2, gin.H{}
			f.request("21", "PUT", path, draft, 200, nil)
			m := previousCatalog(t, f)
			// As on an API restart, do not reuse prepared SELECT * statements
			// from the process that populated the pre-upgrade catalog.
			if f.db.Dialector.Name() == "postgres" {
				pool, err := f.db.DB()
				if err != nil {
					t.Fatal(err)
				}
				pool.SetMaxIdleConns(0)
				pool.SetMaxIdleConns(1)
			}
			if err := m.Up(); err != nil {
				t.Fatal(err)
			}
			var detail skills.Detail
			f.request("21", "GET", path, nil, 200, &detail)
			if detail.Skill.VersionID != s.VersionID || detail.Published == nil || detail.Published.Body != "published" || detail.Draft == nil || detail.Draft.Body != "draft" {
				t.Fatal("catalog upgrade changed release or draft")
			}
		})
	})

	t.Run("protect inline content", func(t *testing.T) {
		dialects(t, func(t *testing.T, f *fixture) {
			m := previousCatalog(t, f,
				"ALTER TABLE skills ADD COLUMN draft TEXT NOT NULL",
				"ALTER TABLE skill_versions ADD COLUMN document TEXT NOT NULL",
				"INSERT INTO skill_versions(id,skill_id,document,name,description,file_names,sha256,size) VALUES(1,1,'original','','','','',0)",
			)
			if err := m.Up(); err == nil || !strings.Contains(err.Error(), "skill_versions.document") {
				t.Fatalf("wanted legacy content warning, got %v", err)
			}
			var value string
			if err := f.db.Raw("SELECT document FROM skill_versions WHERE id=1").Scan(&value).Error; err != nil || value != "original" || !f.db.Migrator().HasColumn("skills", "draft") {
				t.Fatal("failed upgrade modified legacy columns", err)
			}
		})
	})
}

func previousCatalog(t *testing.T, f *fixture, extra ...string) migrate.Migrator {
	t.Helper()
	for _, q := range append([]string{
		"DELETE FROM migrations WHERE migration IN ('2026_12_18_000007_upgrade_skill_catalog','2026_12_18_000008_manage_system_skills')",
		"DELETE FROM skill_versions WHERE skill_id IN (1001,1002)",
		"DELETE FROM skills WHERE workspace_id=0",
		"ALTER TABLE skill_versions DROP COLUMN seed_content",
		"ALTER TABLE skills DROP COLUMN archived",
		"ALTER TABLE skills DROP COLUMN draft_required_tool_ids",
		"ALTER TABLE skill_versions DROP COLUMN required_tool_ids",
	}, extra...) {
		if err := f.db.Exec(q).Error; err != nil {
			t.Fatal(q, err)
		}
	}
	return migrate.Migrator{Folder: "../../../../database/migrations", DB: f.db, Migrator: f.db.Migrator()}
}
