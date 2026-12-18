package skills

import (
	"encoding/json"
	"errors"

	model "github.com/allotroper/floqex/api/app/models/skills"
	"gorm.io/gorm"
)

// Inspect pins versions and lists file names without downloading private
// objects. It is safe to use when validating drafts and checkpointing runs.
func Inspect(db *gorm.DB, workspaceID, userID string, bindings []Binding, personal bool) ([]Resolved, error) {
	return resolve(db, workspaceID, userID, bindings, personal, false)
}

// Resolve always checks the active membership, scope and parent skill again,
// even when a run previously pinned an immutable version with Inspect.
func Resolve(db *gorm.DB, workspaceID, userID string, bindings []Binding, personal bool) ([]Resolved, error) {
	return resolve(db, workspaceID, userID, bindings, personal, true)
}

func resolve(db *gorm.DB, workspaceID, userID string, bindings []Binding, personal, read bool) ([]Resolved, error) {
	if len(bindings) == 0 {
		return nil, nil
	}
	if len(bindings) > 8 {
		return nil, ErrInvalid
	}
	db = private(db)
	if _, err := access(db, workspaceID, userID); err != nil {
		return nil, err
	}
	out := make([]Resolved, 0, len(bindings))
	seen := make(map[string]bool)
	for _, b := range bindings {
		if b.Mode == "" {
			b.Mode = OnDemand
		}
		if seen[b.SkillID] || !validID(b.SkillID) || b.FollowLatest != (b.VersionID == "") || (!b.FollowLatest && !validID(b.VersionID)) || b.Mode != OnDemand && b.Mode != Always {
			return nil, ErrInvalid
		}
		seen[b.SkillID] = true
		r, err := resolveOne(db, workspaceID, userID, b, personal, read)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func resolveOne(db *gorm.DB, workspaceID, userID string, b Binding, personal, read bool) (Resolved, error) {
	var row struct {
		model.Version               `gorm:"embedded"`
		WorkspaceID, OwnerID, Scope string
	}
	fields := "s.workspace_id,s.owner_id,s.scope,v.id,v.skill_id,v.name,v.description,v.file_names,v.required_tool_ids"
	if read {
		fields += ",v.size,v.sha256,v.seed_content"
	}
	q := db.Table("skills AS s").Select(fields).
		Joins("JOIN skill_versions AS v ON v.skill_id=s.id").
		Where("s.id=? AND s.archived=? AND s.enabled=? AND s.version_id IS NOT NULL", b.SkillID, false, true)
	if personal {
		q = q.Where("s.workspace_id=? AND s.scope=? AND s.owner_id=?", workspaceID, Personal, userID)
	} else {
		q = q.Where("(s.workspace_id=? AND s.scope=?) OR (s.workspace_id=? AND s.scope=? AND s.owner_id=?)", workspaceID, Workspace, systemID, Builtin, systemID)
	}
	if b.FollowLatest {
		q = q.Where("v.id=s.version_id")
	} else {
		q = q.Where("v.id=?", b.VersionID)
	}
	if err := q.Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Resolved{}, ErrDenied
		}
		return Resolved{}, err
	}
	required, err := parseTools(row.RequiredToolIDs)
	if err != nil {
		return Resolved{}, err
	}
	b.VersionID, b.FollowLatest = row.ID, false
	r := Resolved{Binding: b, Scope: row.Scope, Name: row.Name, Description: row.Description, Files: map[string]string{}, RequiredToolIDs: required}
	if read {
		c, err := load(db.Statement.Context, model.Skill{ID: b.SkillID, WorkspaceID: row.WorkspaceID, OwnerID: row.OwnerID, Scope: row.Scope}, row.Version)
		if err != nil {
			return Resolved{}, err
		}
		r.Body, r.Files = c.Body, c.Files
	} else {
		var names []string
		if json.Unmarshal([]byte(row.FileNames), &names) != nil || len(names) > maxFiles {
			return Resolved{}, ErrStorage
		}
		for _, name := range names {
			if !allowedFile(name) {
				return Resolved{}, ErrStorage
			}
			r.Files[name] = ""
		}
	}
	return r, nil
}
