package harnessconfig

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/allotroper/floqex/api/app/models/core_app"
	release "github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/models/harness"
	model "github.com/allotroper/floqex/api/app/models/harnessconfig"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

type Release struct {
	ReleaseID string `json:"release_id"`
	VersionID string `json:"version_id"`
}

func private(db *gorm.DB) *gorm.DB { return db.Session(&gorm.Session{Logger: logger.Discard}) }

func authorize(db *gorm.DB, s harness.Scope, owner bool) error {
	if !validID(s.AppID) || !validID(s.WorkspaceID) || !validID(s.UserID) {
		return ErrDenied
	}
	q := db.Table("core_apps AS a").
		Joins("JOIN workspace_has_users AS m ON m.workspace_id=a.workspace_id AND m.user_id=?", s.UserID).
		Joins("JOIN users AS u ON u.id=m.user_id").
		Where("a.workspace_id=? AND a.id=? AND a.mode=? AND u.disabled_at IS NULL AND u.must_change_password=?", s.WorkspaceID, s.AppID, core_app.AppModeHarness, false)
	if owner {
		q = q.Where("a.user_id=?", s.UserID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return ErrDenied
	}
	return nil
}

// Initialize participates in the application creation transaction.
func Initialize(tx *gorm.DB, s harness.Scope, c Config) error {
	if err := authorize(tx, s, true); err != nil {
		return err
	}
	if c.Revision != 1 {
		return ErrInvalid
	}
	c.cloneWorkflowBindings()
	if err := c.validate(tx, s, workflowDraft, true); err != nil {
		return err
	}
	if err := c.validateWorkflows(tx, s.WorkspaceID, workflowDraft, nil); err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return private(tx).Create(&model.Draft{AppID: s.AppID, WorkspaceID: s.WorkspaceID, Revision: c.Revision, Config: string(raw)}).Error
}

func read(tx *gorm.DB, s harness.Scope, lock bool) (Config, error) {
	if err := authorize(tx, s, true); err != nil {
		return Config{}, err
	}
	var d model.Draft
	q := private(tx).Where("workspace_id=? AND app_id=?", s.WorkspaceID, s.AppID)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.Take(&d).Error; err != nil {
		return Config{}, err
	}
	c, err := storedConfig(d.Config, d.Revision)
	// Old root aliases cannot be corrected in the editor because the root
	// is locked. Only repair draft reads, never snapshots or active runs.
	if id := c.RootRole.OutputID(); id == "start" || id == "end" {
		c.RootRole.PublicID = nil
	}
	return c, err
}

// Normalize only persisted data. A submitted draft must pass validation as sent.
// Never rewrite an existing release or change a draft revision on read.
func storedConfig(raw string, revision int64) (Config, error) {
	var c Config
	if json.Unmarshal([]byte(raw), &c) != nil || c.Revision != revision {
		return Config{}, ErrInvalid
	}
	clearLegacyGrant := func(role *Role) {
		if slices.Equal(role.Tools, []string{"quote"}) {
			role.Tools = []string{}
		}
	}
	clearLegacyGrant(&c.RootRole)
	for i := range c.Roles {
		clearLegacyGrant(&c.Roles[i])
	}
	return c, nil
}

func Get(db *gorm.DB, s harness.Scope) (Config, error) {
	c, err := read(db, s, false)
	if err != nil {
		return Config{}, err
	}
	if err := c.normalizeMCP(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// Omission preserves an alias across connection or stage changes. An explicit
// empty string or the internal ID resets it to the default.
func savedNodeID(id string, incoming, previous *string) *string {
	if incoming == nil {
		return previous
	}
	if *incoming == "" || *incoming == id {
		return nil
	}
	return incoming
}

func Save(db *gorm.DB, s harness.Scope, c Config) (Config, error) {
	// Resolving a new fixed alias must not mutate the caller on a failed CAS.
	c.cloneWorkflowBindings()
	err := private(db).Transaction(func(tx *gorm.DB) error {
		previous, err := read(tx, s, true)
		if err != nil {
			return err
		}
		if previous.Revision != c.Revision {
			return ErrConflict
		}
		if c.IncludeSteps == nil {
			// Older editors cannot change an explicit disclosure setting.
			c.IncludeSteps = previous.IncludeSteps
		}
		if err := c.checkConnectionEdit(previous); err != nil {
			return err
		}
		// Clients predating tools or skills must not silently erase a grant. Explicit [] clears it.
		if c.Workflows.omitted(previous.Workflows) {
			return invalid("请刷新页面后重新配置工作流")
		}
		bindings := map[string]*string{}
		for _, b := range previous.WorkflowBindings() {
			bindings[b.ID] = b.PublicID
		}
		for _, b := range c.WorkflowBindings() {
			b.PublicID = savedNodeID(b.ID, b.PublicID, bindings[b.ID])
		}
		bound := map[string]Role{}
		for _, r := range append(previous.Roles, previous.RootRole) {
			bound[r.ID] = r
		}
		for i := -1; i < len(c.Roles); i++ {
			r := &c.RootRole
			if i >= 0 {
				r = &c.Roles[i]
			}
			r.PublicID = savedNodeID(r.ID, r.PublicID, bound[r.ID].PublicID)
			if r.Workflows.omitted(bound[r.ID].Workflows) {
				return invalid("请刷新页面后在画布上重新配置工作流连线")
			}
			if len(bound[r.ID].SkillBindings) > 0 && r.SkillBindings == nil {
				return invalid("请刷新页面后重新配置角色技能")
			}
			if len(bound[r.ID].MCPBindings) > 0 && r.MCPBindings == nil {
				return invalid("请刷新页面后重新配置角色工具")
			}
		}
		// Compare against the locked draft after resolving omitted IDs. Existing
		// root names and IDs stay fixed even when they differ from the template.
		if c.RootRole.ID != previous.RootRole.ID || c.RootRole.Name != previous.RootRole.Name ||
			c.RootRole.OutputID() != previous.RootRole.OutputID() {
			return invalid("主智能体的角色名称和节点 ID 不能修改")
		}
		if err := c.validate(tx, s, workflowDraft, true); err != nil {
			return err
		}
		if err := c.validateWorkflows(tx, s.WorkspaceID, workflowDraft, bound); err != nil {
			return err
		}
		c.Revision++
		raw, err := json.Marshal(c)
		if err != nil {
			return ErrInvalid
		}
		result := tx.Model(&model.Draft{}).Where("workspace_id=? AND app_id=? AND revision=?", s.WorkspaceID, s.AppID, c.Revision-1).
			Updates(map[string]any{"revision": c.Revision, "config": string(raw)})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrConflict
		}
		return nil
	})
	if err != nil {
		return Config{}, err
	}
	return c, nil
}

func Debug(tx *gorm.DB, s harness.Scope, revision int64) (Config, error) {
	c, err := read(tx, s, false)
	if err != nil {
		return Config{}, err
	}
	if c.Revision != revision {
		return Config{}, ErrConflict
	}
	if err := c.validate(tx, s, workflowRelease, true); err != nil {
		return Config{}, err
	}
	return c, nil
}

func Publish(db *gorm.DB, s harness.Scope, revision int64) (Release, error) {
	var res Release
	err := private(db).Transaction(func(tx *gorm.DB) error {
		c, err := read(tx, s, true)
		if err != nil {
			return err
		}
		if c.Revision != revision {
			return ErrConflict
		}
		if err := c.validate(tx, s, workflowRelease, true); err != nil {
			return err
		}
		if err := c.validateWorkflows(tx, s.WorkspaceID, workflowRelease, nil); err != nil {
			return err
		}
		raw, err := json.Marshal(c)
		if err != nil {
			return ErrInvalid
		}
		var v release.Version
		err = tx.Where("workspace_id=? AND app_id=? AND draft_revision=? AND mode=?", s.WorkspaceID, s.AppID, revision, core_app.AppModeHarness).Take(&v).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			v = release.Version{WorkspaceID: s.WorkspaceID, AppID: s.AppID, DraftRevision: &revision, Mode: core_app.AppModeHarness, Snapshot: string(raw)}
			if err := tx.Create(&v).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		var r release.CoreAppRelease
		err = tx.Where("workspace_id=? AND app_id=?", s.WorkspaceID, s.AppID).Take(&r).Error
		now := time.Now()
		if errors.Is(err, gorm.ErrRecordNotFound) {
			r = release.CoreAppRelease{WorkspaceId: s.WorkspaceID, AppId: s.AppID, Mode: v.Mode, VersionID: &v.ID, LastReleaseAt: &now}
			if err := tx.Create(&r).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else if r.Mode != core_app.AppModeHarness || !r.Enabled {
			return ErrDenied
		} else if r.VersionID == nil || *r.VersionID != v.ID {
			result := tx.Model(&r).Updates(map[string]any{"version_id": v.ID, "last_release_at": now, "override_configs": nil})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrConflict
			}
		}
		res = Release{ReleaseID: r.ID, VersionID: v.ID}
		return nil
	})
	if err != nil {
		return Release{}, err
	}
	return res, nil
}

// Published returns the current immutable snapshot to an active workspace member.
// It never falls back to reading a draft.
func Published(tx *gorm.DB, s harness.Scope) (Config, string, error) {
	return published(tx, s, "", true)
}

func validReference(caller harness.Scope, role Role) bool {
	return validID(role.AppID) && role.AppID != caller.AppID &&
		((role.FollowLatest && role.VersionID == "") || (!role.FollowLatest && validID(role.VersionID)))
}

// Resolve loads exactly one application. Expanding its references and
// detecting cross-application cycles belong to the run's snapshot builder.
func Resolve(tx *gorm.DB, caller harness.Scope, role Role) (Config, string, error) {
	if role.hasLocalSettings() || !validReference(caller, role) {
		return Config{}, "", ErrInvalid
	}
	if err := authorize(tx, caller, false); err != nil {
		return Config{}, "", err
	}
	target := caller
	target.AppID = role.AppID
	return published(tx, target, role.VersionID, false)
}

func published(tx *gorm.DB, s harness.Scope, versionID string, checkReferences bool) (Config, string, error) {
	if err := authorize(tx, s, false); err != nil {
		return Config{}, "", err
	}
	var v release.Version
	q := private(tx).Table("core_app_versions AS v").Select("v.*").
		Joins("JOIN core_app_releases AS r ON r.workspace_id=v.workspace_id AND r.app_id=v.app_id AND r.mode=v.mode").
		Where("r.workspace_id=? AND r.app_id=? AND r.mode=? AND r.enabled=? AND r.version_id IS NOT NULL", s.WorkspaceID, s.AppID, core_app.AppModeHarness, true)
	if versionID == "" {
		q = q.Where("r.version_id=v.id")
	} else {
		q = q.Joins("JOIN core_app_versions AS live ON live.id=r.version_id AND live.app_id=r.app_id AND live.workspace_id=r.workspace_id AND live.mode=r.mode").
			Where("v.id=?", versionID)
	}
	err := q.Take(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Config{}, "", ErrNotPublished
	}
	if err != nil {
		return Config{}, "", err
	}
	if v.DraftRevision == nil {
		return Config{}, "", ErrInvalid
	}
	c, err := storedConfig(v.Snapshot, *v.DraftRevision)
	if err != nil {
		return Config{}, "", err
	}
	if err := c.validate(tx, s, workflowRun, checkReferences); err != nil {
		if errors.Is(err, ErrUnconnected) && !errors.Is(err, errDetachedEnd) {
			// An invalid historical snapshot must not expose private node
			// names to a caller referencing this published team.
			return Config{}, "", ErrInvalid
		}
		return Config{}, "", err
	}
	return c, v.ID, nil
}
