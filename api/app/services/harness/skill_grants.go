package harness

import (
	"context"
	"errors"
	"slices"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/skills"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrPersonalSkill = errors.New("个人技能已停用、版本不可用或授权已变更，请核对所选技能")

type Selection struct {
	SkillID   string `json:"skill_id"`
	VersionID string `json:"version_id"`
	Scope     string `json:"scope,omitempty"`
}

func grantQuery(db *gorm.DB, s model.Scope) *gorm.DB {
	return db.Where("workspace_id=? AND user_id=? AND app_id=?", s.WorkspaceID, s.UserID, s.AppID)
}

func conversationOwned(db *gorm.DB, s model.Scope, id string) error {
	if !validID(id) {
		return ErrDenied
	}
	var count int64
	if err := grantQuery(db, s).Table("plaza_chat_conversations").Where("id=? AND mode=?", id, "harness").Count(&count).Error; err != nil {
		return err
	}
	if count != 1 {
		return ErrDenied
	}
	return nil
}

func grantsFor(db *gorm.DB, s model.Scope, conversation string) ([]model.SkillGrant, error) {
	rows := []model.SkillGrant{}
	q := grantQuery(db, s)
	if conversation == "" {
		q = q.Where("scope=? AND target=?", "app", s.AppID)
	} else {
		q = q.Where("(scope=? AND target=?) OR (scope=? AND target=?)", "app", s.AppID, "conversation", conversation)
	}
	err := q.Order("scope, skill_id").Find(&rows).Error
	return rows, err
}

func (s *Service) SkillGrants(ctx context.Context, scope model.Scope, conversation string) ([]model.SkillGrant, error) {
	db := s.db.WithContext(ctx)
	if err := authorizeRun(db, model.Run{Scope: scope, Origin: model.OriginPlaza}); err != nil {
		return nil, err
	}
	if conversation != "" {
		if err := conversationOwned(db, scope, conversation); err != nil {
			return nil, err
		}
	}
	return grantsFor(db, scope, conversation)
}

func deleteGrant(tx *gorm.DB, scope model.Scope, id string) error {
	if err := one(grantQuery(tx, scope).Where("id=?", id).Delete(&model.SkillGrant{})); err != nil {
		return err
	}
	return tx.Where("workspace_id=? AND user_id=? AND grant_id=?", scope.WorkspaceID, scope.UserID, id).Delete(&model.ScriptGrant{}).Error
}

func (s *Service) RevokeSkillGrant(ctx context.Context, scope model.Scope, id string) error {
	if !validID(id) || !validID(scope.AppID) {
		return ErrInvalid
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := activeMember(tx, scope.WorkspaceID, scope.UserID); err != nil {
			return err
		}
		var row model.SkillGrant
		err := grantQuery(tx, scope).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrDenied
		}
		if err != nil {
			return err
		}
		return deleteGrant(tx, scope, id)
	})
}

func (s *Service) RevokeSkillScripts(ctx context.Context, workspace, user, skillID string) error {
	if !validID(skillID) {
		return ErrInvalid
	}
	db := s.db.WithContext(ctx)
	if _, err := activeMember(db, workspace, user); err != nil {
		return err
	}
	return db.Where("workspace_id=? AND user_id=? AND skill_id=?", workspace, user, skillID).Delete(&model.ScriptGrant{}).Error
}

func (a *agentState) selectSkills(tx *gorm.DB, r model.Run, conversation string, in Submission) error {
	if in.SkipPersonal {
		if len(in.PersonalSkills)+len(in.ExcludedSkills) > 0 || in.ExpectedGrants != nil {
			return ErrInvalid
		}
		return nil
	}
	if len(in.PersonalSkills) > 8 || len(in.ExcludedSkills) > 16 {
		return ErrInvalid
	}
	rows, err := grantsFor(tx, r.Scope, conversation)
	if err != nil {
		return err
	}
	// A different tab may have changed the durable grants since the picker
	// was opened. Never add invisible permissions to this submission.
	if in.ExpectedGrants != nil {
		ids := make([]string, len(rows))
		for i, row := range rows {
			ids[i] = row.ID
		}
		if !slices.Equal(ids, *in.ExpectedGrants) {
			return ErrConflict
		}
	}
	persistentCount := map[string]int{}
	effective := map[string]model.SkillGrant{}
	for _, row := range rows {
		effective[row.SkillID] = row
		persistentCount[row.Scope]++
	}
	seen := map[string]bool{}
	for _, id := range in.ExcludedSkills {
		if !validID(id) || seen[id] {
			return ErrInvalid
		}
		seen[id] = true
		delete(effective, id)
	}
	for _, input := range in.PersonalSkills {
		if !validID(input.SkillID) || !validID(input.VersionID) || seen[input.SkillID] {
			return ErrInvalid
		}
		seen[input.SkillID] = true
		row := model.SkillGrant{WorkspaceID: r.WorkspaceID, UserID: r.UserID, AppID: r.AppID, SkillID: input.SkillID, VersionID: input.VersionID, Scope: input.Scope}
		switch row.Scope {
		case "", "task":
			row.Scope = "task"
			row.Target = r.ID
			row.ID = r.ID
		case "conversation":
			row.Target = conversation
		case "app":
			row.Target = r.AppID
		default:
			return ErrInvalid
		}
		if row.Scope != "task" {
			replacing := false
			for _, old := range rows {
				if old.SkillID == row.SkillID && old.Scope == row.Scope {
					replacing = true
					if old.VersionID == row.VersionID {
						row.ID = old.ID
						break
					}
					if err := deleteGrant(tx, r.Scope, old.ID); err != nil {
						return err
					}
				}
			}
			if !replacing {
				persistentCount[row.Scope]++
				if persistentCount[row.Scope] > 8 {
					return ErrInvalid
				}
			}
			if row.ID == "" {
				row.ID = snowflake.GetStringID()
				res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected != 1 {
					return ErrConflict
				}
			}
		}
		effective[row.SkillID] = row
	}
	if len(effective) > 8 {
		return ErrInvalid
	}
	for _, row := range effective {
		a.Personal = append(a.Personal, row)
	}
	slices.SortFunc(a.Personal, func(x, y model.SkillGrant) int {
		if x.SkillID < y.SkillID {
			return -1
		}
		if x.SkillID > y.SkillID {
			return 1
		}
		return 0
	})
	if len(a.Personal) == 0 {
		return nil
	}
	_, err = a.personalBindings(tx, r, conversation)
	if errors.Is(err, ErrDenied) {
		return ErrPersonalSkill
	}
	return err
}

// Only the initiating user's root task can use these bindings. They never enter
// a shared draft, release, delegation payload or the next turn's chat history.
func (a *agentState) personalBindings(db *gorm.DB, r model.Run, conversation string) ([]skills.Binding, error) {
	if len(a.Personal) == 0 {
		return nil, nil
	}
	if r.Origin != model.OriginPlaza {
		return nil, ErrDenied
	}
	if conversation == "" {
		var session model.AgentSession
		if err := db.Select("conversation_id").Where("run_id=?", r.ID).Take(&session).Error; err != nil {
			return nil, err
		}
		if session.ConversationID == nil {
			return nil, ErrDenied
		}
		conversation = *session.ConversationID
	}
	if err := conversationOwned(db, r.Scope, conversation); err != nil {
		return nil, err
	}
	var bindings []skills.Binding
	for _, g := range a.Personal {
		if g.Scope == "task" {
			if g.ID != r.ID || g.Target != r.ID {
				return nil, ErrDenied
			}
		} else {
			if !(g.Scope == "app" && g.Target == r.AppID || g.Scope == "conversation" && g.Target == conversation) {
				return nil, ErrDenied
			}
			var n int64
			if err := grantQuery(db, r.Scope).Model(&model.SkillGrant{}).Where("id=? AND scope=? AND target=? AND skill_id=? AND version_id=?", g.ID, g.Scope, g.Target, g.SkillID, g.VersionID).Count(&n).Error; err != nil {
				return nil, err
			}
			if n != 1 {
				return nil, ErrDenied
			}
		}
		bindings = append(bindings, skills.Binding{SkillID: g.SkillID, VersionID: g.VersionID, Mode: skills.Always})
	}
	items, err := skills.Inspect(db, r.WorkspaceID, r.UserID, bindings, true)
	if err != nil {
		return nil, ErrDenied
	}
	if err := a.Config.RootRole.CheckSkillTools(items); err != nil {
		return nil, err
	}
	if a.SkillNames == nil {
		a.SkillNames = map[string]string{}
	}
	for _, item := range items {
		a.SkillNames[item.Binding.VersionID] = item.Name
	}
	return bindings, nil
}
