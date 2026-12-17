package migrations

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/allotroper/floqex/api/app/models"
	release "github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/models/harnessconfig"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func init() {
	migrate.AddDB("2026_12_17_000003_add_harness_config", func(db *gorm.DB) error {
		if err := db.AutoMigrate(&harnessconfig.Draft{}, &release.Version{}); err != nil {
			return err
		}
		for _, column := range []string{"Enabled", "VersionID"} {
			if db.Migrator().HasColumn(&release.CoreAppRelease{}, column) {
				continue
			}
			if err := db.Migrator().AddColumn(&release.CoreAppRelease{}, column); err != nil {
				return err
			}
		}
		return backfillWorkflowVersions(db.Session(&gorm.Session{Logger: logger.Discard}))
	}, func(m gorm.Migrator, _ *sql.DB) {
		m.DropColumn(&release.CoreAppRelease{}, "VersionID")
		m.DropTable(&release.Version{}, &harnessconfig.Draft{})
	})
}

// Migration commands run before Snowflake initialization. Reuse the existing
// unique release ID for the first version in its own table. Never rewrite the
// original mode, timestamps or inline graph.
func backfillWorkflowVersions(db *gorm.DB) error {
	var rows []struct {
		ID, WorkspaceID, AppID, OverrideConfigs string
		LastReleaseAt                           *time.Time
	}
	return db.Table("core_app_releases").Select("core_app_releases.id, core_app_releases.workspace_id, core_app_releases.app_id, core_app_releases.override_configs, core_app_releases.last_release_at").
		Joins("JOIN core_apps AS a ON a.id=core_app_releases.app_id AND a.workspace_id=core_app_releases.workspace_id").
		Where("core_app_releases.version_id IS NULL AND core_app_releases.enabled=? AND core_app_releases.mode IN ? AND a.mode IN ? AND core_app_releases.override_configs IS NOT NULL", true, []string{"", "workflow"}, []string{"", "workflow"}).
		FindInBatches(&rows, 32, func(tx *gorm.DB, _ int) error {
			for _, row := range rows {
				if !hasWorkflowSnapshot(row.OverrideConfigs) {
					continue
				}
				err := tx.Transaction(func(tr *gorm.DB) error {
					r := tr.Table("core_app_releases").Where("id=? AND version_id IS NULL", row.ID).UpdateColumn("version_id", row.ID)
					if r.Error != nil || r.RowsAffected == 0 {
						return r.Error
					}
					v := release.Version{BaseModel: models.BaseModel{ID: row.ID}, WorkspaceID: row.WorkspaceID, AppID: row.AppID, Mode: "workflow", Snapshot: row.OverrideConfigs}
					if row.LastReleaseAt != nil {
						v.CreatedAt = *row.LastReleaseAt
					}
					return tr.Create(&v).Error
				})
				if err != nil {
					return err
				}
			}
			return nil
		}).Error
}

// Only inspect the persisted envelope. Never instantiate tools from legacy
// data or rewrite nodes that an older release knew how to execute.
func hasWorkflowSnapshot(raw string) bool {
	var payload struct {
		Workflow struct {
			Graph struct {
				Nodes []struct {
					Slug string `json:"slug"`
				} `json:"nodes"`
			} `json:"graph"`
		} `json:"workflow"`
	}
	if json.Unmarshal([]byte(raw), &payload) != nil {
		return false
	}
	hasStart := false
	for _, n := range payload.Workflow.Graph.Nodes {
		if n.Slug == "" {
			return false
		}
		if n.Slug == "start" {
			hasStart = true
		}
	}
	return hasStart
}
