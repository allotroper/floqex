package skills

import (
	"errors"
	"strconv"

	model "github.com/allotroper/floqex/api/app/models/skills"
	member "github.com/allotroper/floqex/api/app/models/workspace_has_user"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

func private(db *gorm.DB) *gorm.DB {
	return db.Session(&gorm.Session{Logger: logger.Discard})
}

func validID(id string) bool {
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}

func access(db *gorm.DB, workspaceID, userID string) (bool, error) {
	if !validID(workspaceID) || !validID(userID) {
		return false, ErrDenied
	}
	var roles []string
	err := db.Table("workspace_has_users AS m").Joins("JOIN users AS u ON u.id=m.user_id").
		Where("m.workspace_id=? AND m.user_id=? AND u.disabled_at IS NULL AND u.must_change_password=?", workspaceID, userID, false).
		Pluck("m.role", &roles).Error
	if err != nil {
		return false, err
	}
	if len(roles) != 1 {
		return false, ErrDenied
	}
	switch roles[0] {
	case member.RoleOwner, member.RoleAdmin:
		return true, nil
	case member.RoleMember:
		return false, nil
	}
	return false, ErrDenied
}

func (l Library) visible(db *gorm.DB, manager bool) *gorm.DB {
	q := db.Model(&model.Skill{}).Where("skills.archived=?", false)
	system := db.Where("skills.workspace_id=? AND skills.owner_id=? AND skills.scope=?", systemID, systemID, Builtin)
	if l.adminScope == Builtin {
		return q.Where(system)
	}
	if l.adminScope == Workspace {
		return q.Where("skills.workspace_id=? AND skills.scope=?", l.workspaceID, Workspace)
	}
	team := db.Where("skills.scope=?", Workspace)
	if !manager {
		team = team.Where("skills.enabled=? AND skills.version_id IS NOT NULL", true)
	}
	local := db.Where("skills.workspace_id=?", l.workspaceID).Where(team.Or("skills.scope=? AND skills.owner_id=?", Personal, l.userID))
	return q.Where(local.Or(system.Where("skills.enabled=? AND skills.version_id IS NOT NULL", true)))
}

func (l Library) lookup(db *gorm.DB, id string, manager, lock bool) (model.Skill, error) {
	var s model.Skill
	if !validID(id) {
		return s, ErrInvalid
	}
	q := l.visible(db, manager)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := q.Where("id=?", id).Take(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return s, ErrDenied
	}
	return s, err
}

func (l Library) writable(db *gorm.DB, id string, revision int64, lock bool) (model.Skill, error) {
	manager, err := l.access(db)
	if err != nil {
		return model.Skill{}, err
	}
	s, err := l.lookup(db, id, manager, lock)
	if err != nil {
		return s, err
	}
	if !l.canEdit(s.Scope, manager) || !validOwner(s.Scope, s.OwnerID) {
		return s, ErrDenied
	}
	if revision <= 0 {
		return s, ErrInvalid
	}
	if revision != s.Revision {
		return s, ErrConflict
	}
	return s, nil
}

func summary(s model.Skill, version model.Version, canEdit bool) (Skill, error) {
	out := Skill{ID: s.ID, Scope: s.Scope, Source: s.Source, Revision: s.Revision, Enabled: s.Enabled, HasDraft: canEdit && s.Draft.Name != ""}
	if s.Scope == Workspace {
		out.WorkspaceID = s.WorkspaceID
	}
	if s.VersionID != nil {
		ids, err := parseTools(version.RequiredToolIDs)
		if err != nil {
			return Skill{}, err
		}
		out.RequiredToolIDs = ids
		out.VersionID, out.Name, out.Description = *s.VersionID, version.Name, version.Description
	} else if canEdit {
		out.Name, out.Description = s.Draft.Name, s.Draft.Description
	}
	return out, nil
}

// List uses a single projection for both the current head and published labels.
// Ordinary members can see neither unpublished workspace skills nor later drafts.
func (l Library) List() (Catalog, error) {
	db := l.db
	manager, err := l.access(db)
	if err != nil {
		return Catalog{}, err
	}
	out := Catalog{CanManage: manager, Skills: []Skill{}}
	var rows []struct {
		model.Skill                        `gorm:"embedded"`
		Name, Description, RequiredToolIDs string
	}
	err = l.visible(db, manager).
		Select("skills.id, skills.workspace_id, scope, source, revision, enabled, version_id, draft_name, draft_description, v.name, v.description, v.required_tool_ids").
		Joins("LEFT JOIN skill_versions AS v ON v.skill_id=skills.id AND v.id=skills.version_id").
		Order("skills.workspace_id = 0 DESC, skills.id DESC").Scan(&rows).Error
	if err != nil {
		return Catalog{}, err
	}
	for _, r := range rows {
		if r.VersionID != nil && r.Name == "" {
			return Catalog{}, ErrStorage
		}
		item, err := summary(r.Skill, model.Version{Name: r.Name, Description: r.Description, RequiredToolIDs: r.RequiredToolIDs}, l.canEdit(r.Scope, manager))
		if err != nil {
			return Catalog{}, err
		}
		out.Skills = append(out.Skills, item)
	}
	return out, nil
}

func version(db *gorm.DB, id, versionID string) (model.Version, error) {
	var v model.Version
	err := db.Where("id=? AND skill_id=?", versionID, id).Take(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return v, ErrDenied
	}
	return v, err
}

func (l Library) Get(id string) (Detail, error) {
	db := l.db
	manager, err := l.access(db)
	if err != nil {
		return Detail{}, err
	}
	s, err := l.lookup(db, id, manager, false)
	if err != nil {
		return Detail{}, err
	}
	var d Detail
	var v model.Version
	if s.VersionID != nil {
		v, err = version(db, id, *s.VersionID)
		if err != nil {
			return Detail{}, err
		}
		d.Published, err = load(db.Statement.Context, s, v)
		if err != nil {
			return Detail{}, err
		}
	}
	d.Skill, err = summary(s, v, l.canEdit(s.Scope, manager))
	if err != nil {
		return Detail{}, err
	}
	if d.Skill.HasDraft {
		d.Draft, err = content(s.Draft)
	}
	return d, err
}

func insert(tx *gorm.DB, workspaceID, userID, scope, source string, c Content) (Skill, error) {
	d, err := c.document()
	if err != nil {
		return Skill{}, err
	}
	s := model.Skill{ID: snowflake.GetStringID(), WorkspaceID: workspaceID, OwnerID: userID, Scope: scope, Source: source, Revision: 1, Draft: d}
	if err := tx.Create(&s).Error; err != nil {
		return Skill{}, err
	}
	return summary(s, model.Version{}, true)
}

func (l Library) create(scope, source string, c Content) (Skill, error) {
	db := l.db
	manager, err := l.access(db)
	if err != nil {
		return Skill{}, err
	}
	if l.adminScope != "" {
		if scope != "" {
			return Skill{}, ErrInvalid
		}
		if l.adminScope == Builtin {
			return insert(db, systemID, systemID, Builtin, Builtin, c)
		}
		var out Skill
		err = l.write(func(tx *gorm.DB) error {
			var err error
			out, err = insert(tx, l.workspaceID, systemID, Workspace, source, c)
			return err
		})
		return out, err
	}
	if scope != Personal && scope != Workspace {
		return Skill{}, ErrInvalid
	}
	if scope == Workspace && !manager {
		return Skill{}, ErrDenied
	}
	return insert(db, l.workspaceID, l.userID, scope, source, c)
}

func (l Library) Create(scope string, c Content) (Skill, error) {
	return l.create(scope, "manual", c)
}

// CreateAgentDraft participates in the scheduler's transaction. Neither scope,
// scripts nor publication state are controllable by the calling model.
func CreateAgentDraft(tx *gorm.DB, workspaceID, userID, name, description, body string) (string, error) {
	s, err := MemberLibrary(tx, workspaceID, userID).create(Personal, "agent", Content{Name: name, Description: description, Body: body})
	return s.ID, err
}

func (l Library) edit(id string, revision int64, apply func(*gorm.DB, *model.Skill) error) (Skill, error) {
	var out Skill
	err := l.write(func(tx *gorm.DB) error {
		s, err := l.writable(tx, id, revision, true)
		if err != nil {
			return err
		}
		if err = apply(tx, &s); err != nil {
			return err
		}
		s.Revision++
		r := tx.Model(&s).Where("workspace_id=? AND scope=? AND revision=?", l.workspaceID, s.Scope, revision).
			Select("Revision", "Enabled", "VersionID", "Archived", "draft_name", "draft_description", "draft_body", "draft_files", "draft_required_tool_ids", "UpdatedAt").Updates(&s)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrConflict
		}
		var v model.Version
		if s.VersionID != nil {
			v, err = version(tx, id, *s.VersionID)
			if err != nil {
				return err
			}
		}
		out, err = summary(s, v, true)
		return err
	})
	return out, err
}

func (l Library) Save(id string, revision int64, c Content) (Skill, error) {
	return l.edit(id, revision, func(tx *gorm.DB, s *model.Skill) error {
		// Older editors must not silently erase dependencies. Only an
		// explicitly supplied empty array can clear an existing list.
		if c.RequiredToolIDs == nil {
			previous := s.Draft.RequiredToolIDs
			if s.Draft.Name == "" && s.VersionID != nil {
				v, err := version(tx, id, *s.VersionID)
				if err != nil {
					return err
				}
				previous = v.RequiredToolIDs
			}
			if previous != "[]" {
				return ErrRequiredTool
			}
		}
		d, err := c.document()
		s.Draft = d
		return err
	})
}

func (l Library) SetEnabled(id string, revision int64, enabled bool) (Skill, error) {
	return l.edit(id, revision, func(tx *gorm.DB, s *model.Skill) error {
		if s.VersionID == nil {
			return ErrInvalid
		}
		if enabled {
			v, err := version(tx, id, *s.VersionID)
			if err != nil {
				return err
			}
			ids, err := parseTools(v.RequiredToolIDs)
			if err != nil {
				return err
			}
			if err := l.checkTools(tx, ids, true); err != nil {
				return err
			}
		}
		s.Enabled = enabled
		return nil
	})
}

func (l Library) Archive(id string, revision int64) (Skill, error) {
	return l.edit(id, revision, func(_ *gorm.DB, s *model.Skill) error {
		s.Archived, s.Enabled = true, false
		return nil
	})
}

// Submit copies only the expressly shared published content into a new,
// unapproved workspace draft. Personal edits, version history and grants stay private.
func Submit(db *gorm.DB, workspaceID, userID, id string, revision int64) (Skill, error) {
	l := MemberLibrary(db, workspaceID, userID)
	db = l.db
	s, err := l.writable(db, id, revision, false)
	if err != nil {
		return Skill{}, err
	}
	if s.Scope != Personal || s.VersionID == nil || !s.Enabled {
		return Skill{}, ErrDenied
	}
	v, err := version(db, id, *s.VersionID)
	if err != nil {
		return Skill{}, err
	}
	c, err := load(db.Statement.Context, s, v)
	if err != nil {
		return Skill{}, err
	}
	var draft Skill
	_, err = l.edit(id, revision, func(tx *gorm.DB, current *model.Skill) error {
		if current.Scope != Personal || current.VersionID == nil || *current.VersionID != v.ID || !current.Enabled {
			return ErrConflict
		}
		draft, err = insert(tx, workspaceID, userID, Workspace, current.Source, *c)
		return err
	})
	return draft, err
}
