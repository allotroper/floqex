package migrations

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"github.com/allotroper/floqex/api/app/models/skills"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	migrate.AddDB("2026_12_18_000008_manage_system_skills", manageSystemSkills, nil)
}

// Preserve the two bundled releases, including IDs pinned by old applications.
// Migrations run before MinIO initialization. Only these original text releases
// carry their bytes in the database. Future publications use the private store.
func manageSystemSkills(db *gorm.DB) error {
	m := db.Migrator()
	if !m.HasColumn(&skills.Version{}, "SeedContent") {
		if err := m.AddColumn(&skills.Version{}, "SeedContent"); err != nil {
			return err
		}
	}
	for _, seed := range []struct{ id, versionID, name, description, body string }{
		{"1001", "100101", "会议纪要", "整理会议记录，区分已决定事项和待确认问题。",
			"按「会议结论」「行动项」「待确认问题」整理。每条行动项列出负责人、完成时间和验收条件。仅写入原文明确的信息，缺失的字段标为待确认。将相互冲突的说法单独列出。"},
		{"1002", "100201", "文案审校", "对照用户提供的素材，核查文案中的事实、数字和承诺。",
			"逐项检查稿件中的数值、日期、产品规格和承诺，标明依据不足的表述及原因。保留已有事实和目标受众，给出一份可直接使用的修订稿，另列需用户确认的内容。"},
	} {
		var n int64
		if err := db.Model(&skills.Skill{}).Where("id=?", seed.id).Count(&n).Error; err != nil {
			return err
		}
		if n != 0 {
			continue
		}
		raw, err := json.Marshal(map[string]any{"name": seed.name, "description": seed.description, "body": seed.body, "files": map[string]string{}})
		if err != nil {
			return err
		}
		data := string(raw)
		v := skills.Version{ID: seed.versionID, SkillID: seed.id, Name: seed.name, Description: seed.description, FileNames: "null", RequiredToolIDs: "[]", SHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), Size: int64(len(raw)), SeedContent: &data}
		s := skills.Skill{ID: seed.id, WorkspaceID: "0", OwnerID: "0", Scope: "builtin", Source: "builtin", Revision: 1, Enabled: true, VersionID: &v.ID}
		if err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(&s).Error; err != nil {
				return err
			}
			return tx.Create(&v).Error
		}); err != nil {
			return err
		}
	}
	return nil
}
