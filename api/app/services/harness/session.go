package harness

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	model "github.com/allotroper/floqex/api/app/models/harness"
	conv "github.com/allotroper/floqex/api/app/models/plaza_chat_conversation"
	msg "github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	"github.com/allotroper/floqex/api/app/services/attachments"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	Paused   = "paused"
	Canceled = "canceled"
)

type Submission struct {
	Attachments    attachments.Inputs  `json:"attachments,omitempty"`
	Workflow       *cfg.WorkflowChoice `json:"workflow,omitempty"`
	ExpectedGrants *[]string           `json:"expected_skill_grants,omitempty"`
	SkipPersonal   bool                `json:"skip_personal_skills,omitempty"`
	PersonalSkills []Selection         `json:"personal_skills,omitempty"`
	ExcludedSkills []string            `json:"excluded_skills,omitempty"`
	RequestID      string              `json:"request_id"`
	Query          string              `json:"query"`
	ConversationID string              `json:"conversation_id,omitempty"`
	DraftRevision  int64               `json:"draft_revision,omitempty"`
	FailurePolicy  string              `json:"failure_policy,omitempty"`
}

func validID(id string) bool {
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}
func validKey(s string) bool {
	return len(s) > 0 && len(s) <= 128 && strings.TrimSpace(s) == s && !strings.ContainsRune(s, 0) && utf8.ValidString(s)
}

func authorizeRun(db *gorm.DB, r model.Run) error {
	_, err := authorizeMember(db, r)
	return err
}

// User runs are issued by the member directly. API runs keep the key as
// their owner. The issuer authorizes shared resources, service-account MCP
// tools and confirmations, never a personal credential or conversation.
func authorizeMember(db *gorm.DB, r model.Run) (model.Scope, error) {
	if r.Origin == model.OriginAPI {
		return apiMember(db, r.Scope)
	}
	return r.Scope, authorizeUserRun(db, r)
}

func authorizeUserRun(db *gorm.DB, r model.Run) error {
	if r.Origin == "" {
		return authorize(db, r.Scope)
	}
	if !validID(r.WorkspaceID) || !validID(r.UserID) || !validID(r.AppID) {
		return ErrDenied
	}
	q := db.Table("core_apps AS a").
		Joins("JOIN workspace_has_users AS m ON m.workspace_id = a.workspace_id AND m.user_id = ?", r.UserID).
		Joins("JOIN users AS u ON u.id = m.user_id").
		Where("a.id = ? AND a.workspace_id = ? AND a.mode = ? AND u.disabled_at IS NULL AND u.must_change_password = ?", r.AppID, r.WorkspaceID, "harness", false)
	switch r.Origin {
	case model.OriginDebug:
		q = q.Where("a.user_id = ?", r.UserID)
	case model.OriginPlaza:
		q = q.Joins("JOIN core_app_releases AS rel ON rel.app_id = a.id AND rel.workspace_id = a.workspace_id AND rel.mode = a.mode AND rel.enabled = ?", true)
	default:
		return ErrDenied
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return err
	}
	if n != 1 {
		return ErrDenied
	}
	return nil
}

// SubmitAgent takes identity and execution mode exclusively from the authenticated
// route. The idempotency digest covers client intent, independent of later releases.
func (s *Service) SubmitAgent(ctx context.Context, scope model.Scope, origin string, in Submission) (RunView, error) {
	if origin != model.OriginDebug && origin != model.OriginPlaza {
		return RunView{}, ErrDenied
	}
	r, err := s.submitAgent(ctx, scope, origin, in)
	if err != nil {
		return RunView{}, err
	}
	return s.Snapshot(ctx, scope, r.ID)
}

func (s *Service) submitAgent(ctx context.Context, scope model.Scope, origin string, in Submission) (model.Run, error) {
	if !validKey(in.RequestID) || len(in.Query) > 32<<10 || strings.TrimSpace(in.Query) == "" && len(in.Attachments) == 0 || !utf8.ValidString(in.Query) || strings.ContainsRune(in.Query, 0) ||
		(in.ConversationID != "" && !validID(in.ConversationID)) ||
		(origin == model.OriginDebug && (in.ConversationID != "" || in.DraftRevision < 1 || in.SkipPersonal || in.ExpectedGrants != nil || len(in.PersonalSkills)+len(in.ExcludedSkills) > 0)) ||
		(origin == model.OriginPlaza && in.DraftRevision != 0) ||
		(in.FailurePolicy != "" && in.FailurePolicy != "required" && in.FailurePolicy != "fail_fast" && in.FailurePolicy != "best_effort") {
		return model.Run{}, ErrInvalid
	}
	for _, attachment := range in.Attachments {
		if attachment.Field != "" {
			return model.Run{}, ErrInvalid
		}
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return model.Run{}, ErrInvalid
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(append([]byte(origin), raw...)))
	r := model.Run{ID: snowflake.GetStringID(), Origin: origin, Scope: scope, RequestID: in.RequestID, Digest: digest, Status: Queued, Revision: 1}
	// Consult the accepted receipt before dereferencing a short-lived URL.
	if len(in.Attachments) > 0 {
		db := s.db.WithContext(ctx)
		if err = authorizeRun(db, r); err != nil {
			return model.Run{}, err
		}
		var old model.Run
		err = db.Where("workspace_id=? AND user_id=? AND app_id=? AND request_id=?", scope.WorkspaceID, scope.UserID, scope.AppID, in.RequestID).Take(&old).Error
		if err == nil {
			if old.Digest != digest || old.Origin != origin {
				return model.Run{}, ErrConflict
			}
			return old, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return model.Run{}, err
		}
		in.Attachments, err = attachments.Prepare(ctx, db, agentImages(r, nil).Scope, in.RequestID, digest, in.Attachments)
		if err != nil {
			return model.Run{}, err
		}
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		member, err := authorizeMember(tx, r)
		if err != nil {
			return err
		}
		result := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "workspace_id"}, {Name: "user_id"}, {Name: "app_id"}, {Name: "request_id"}}, DoNothing: true}).Create(&r)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			var old model.Run
			if err := tx.Where("workspace_id=? AND user_id=? AND app_id=? AND request_id=?", scope.WorkspaceID, scope.UserID, scope.AppID, in.RequestID).Take(&old).Error; err != nil {
				return err
			}
			if old.Digest != digest || old.Origin != origin {
				return ErrConflict
			}
			r = old
			return nil
		}
		session := model.AgentSession{RunID: r.ID, Query: in.Query}
		var config cfg.Config
		var history string
		switch origin {
		case model.OriginDebug:
			config, err = cfg.Debug(tx, scope, in.DraftRevision)
			session.VersionID = "draft-" + strconv.FormatInt(in.DraftRevision, 10)
		case model.OriginPlaza, model.OriginAPI:
			config, session.VersionID, err = cfg.Published(tx, member)
			if err == nil {
				if origin == model.OriginAPI {
					history, err = prepareAPIChat(tx, r, &session, in.ConversationID)
				} else {
					history, err = prepareChat(tx, r, &session, in.ConversationID, in.Attachments)
				}
			}
		default:
			return ErrInvalid
		}
		if err != nil {
			return err
		}
		if in.FailurePolicy != "" {
			config.FailurePolicy = in.FailurePolicy
		}
		state := newState(config, in.Query, history)
		if err = state.chooseWorkflow(in.Workflow, origin); err != nil {
			return err
		}
		if err = state.pin(tx, member, origin); err != nil {
			return err
		}
		if err = state.bindAttachments(tx, r, session, in.Attachments); err != nil {
			return err
		}
		if origin == model.OriginPlaza && session.ConversationID != nil {
			if state.Flows != nil && state.Flows.Manual != nil && state.Flows.Manual.Mode == "direct" {
				in.SkipPersonal = true
			}
			if err = state.selectSkills(tx, r, *session.ConversationID, in); err != nil {
				return err
			}
		}
		if err := state.beginTask(r.ID, "root", in.Query); err != nil {
			return err
		}
		session.State, err = state.encode()
		if errors.Is(err, errBudget) {
			return fmt.Errorf("%w: 任务步骤或状态超出运行限制", cfg.ErrInvalid)
		}
		if err != nil {
			return err
		}
		if err = state.flush(tx); err != nil {
			return err
		}
		if err = tx.Create(&session).Error; err != nil {
			return err
		}
		return event(tx, r, state.FirstStep, "run.submitted")
	})
	if err != nil {
		return model.Run{}, err
	}
	return r, nil
}

func prepareChat(tx *gorm.DB, r model.Run, session *model.AgentSession, conversationID string, files attachments.Inputs) (string, error) {
	// Resolve the exact release carrying this version. A simultaneous publish
	// must never bind a turn to a different version's release.
	var release struct{ ID string }
	if err := tx.Table("core_app_releases").Select("id").Where("workspace_id=? AND app_id=? AND mode=? AND version_id=?", r.WorkspaceID, r.AppID, "harness", session.VersionID).Take(&release).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", ErrConflict
		}
		return "", err
	}
	session.ReleaseID = &release.ID
	var c conv.PlazaChatConversation
	var history string
	if conversationID == "" {
		title := []rune(strings.TrimSpace(session.Query))
		if len(title) == 0 && len(files) > 0 {
			title = []rune(files.Title())
		}
		inputs := json.RawMessage("{}")
		c = conv.PlazaChatConversation{WorkspaceId: r.WorkspaceID, UserId: &r.UserID, AppId: r.AppID, AppReleaseId: release.ID, Title: string(title[:min(len(title), 80)]), Mode: "harness", Inputs: &inputs}
		if err := tx.Create(&c).Error; err != nil {
			return "", err
		}
	} else {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND workspace_id=? AND user_id=? AND app_id=? AND mode=?", conversationID, r.WorkspaceID, r.UserID, r.AppID, "harness").Take(&c).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", ErrDenied
		}
		if err != nil {
			return "", err
		}
		history, err = chatHistory(tx, r, c.ID)
		if err != nil {
			return "", err
		}
	}
	session.ConversationID = &c.ID
	return history, nil
}

func conversationTurns(tx *gorm.DB, r model.Run, id string) *gorm.DB {
	return tx.Table("harness_sessions AS s").Joins("JOIN harness_runs AS r ON r.id=s.run_id").
		Where("s.conversation_id=? AND r.origin=? AND r.workspace_id=? AND r.user_id=? AND r.app_id=?",
			id, r.Origin, r.WorkspaceID, r.UserID, r.AppID)
}

// The caller holds the conversation lock until the new session is inserted.
// Only successful, paired turns enter the root context. Children see their assignment alone.
func chatHistory(tx *gorm.DB, r model.Run, id string) (string, error) {
	var pending int64
	err := conversationTurns(tx, r, id).Where("r.status IN ?", []string{Running, Queued, Paused, WaitingApproval}).Count(&pending).Error
	if err != nil {
		return "", err
	}
	if pending != 0 {
		if r.Origin == model.OriginAPI {
			return "", ErrConversationBusy
		}
		return "", ErrConflict
	}
	var rows []model.AgentSession
	err = conversationTurns(tx, r, id).Select("s.query, s.answer").Where("r.status=?", Succeeded).
		Order("r.created_at DESC,r.id DESC").Limit(8).Scan(&rows).Error
	if err != nil {
		return "", err
	}
	var history string
	for _, row := range rows {
		b, _ := json.Marshal(map[string]string{"user": row.Query, "assistant": row.Answer})
		if len(b)+1+len(history) > 32<<10 {
			break
		}
		history = string(b) + "\n" + history
	}
	return history, nil
}

func chatMessage(tx *gorm.DB, r model.Run, session model.AgentSession, role, content string, linkImages bool) error {
	if session.ConversationID == nil || session.ReleaseID == nil {
		return ErrCheckpoint
	}
	row := msg.PlazaChatMessage{WorkspaceId: r.WorkspaceID, AppId: r.AppID, AppReleaseId: *session.ReleaseID, ConversationId: *session.ConversationID, RunID: &r.ID, Role: role, Content: content, IsFinal: true}
	if err := tx.Create(&row).Error; err != nil {
		return err
	}
	if linkImages {
		if err := attachments.LinkMessage(tx, agentImages(r, &session), row.ID); err != nil {
			return err
		}
	}
	return one(tx.Table("plaza_chat_conversations").Where("id=? AND workspace_id=? AND user_id=? AND app_id=?", *session.ConversationID, r.WorkspaceID, r.UserID, r.AppID).Update("last_message_at", time.Now().UTC()))
}
