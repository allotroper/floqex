package harness

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	model "github.com/allotroper/floqex/api/app/models/harness"
	ledger "github.com/allotroper/floqex/api/app/models/toolruntime"
	member "github.com/allotroper/floqex/api/app/models/workspace_has_user"
	"github.com/allotroper/floqex/api/app/services/mcp"
	rt "github.com/allotroper/floqex/api/app/services/toolruntime"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ToolView contains no credential, provider context, argument values or receipt.
type ToolView struct {
	SkillPath        string   `json:"skill_path,omitempty"`
	SkillScope       string   `json:"skill_scope,omitempty"`
	SkillVersionID   string   `json:"skill_version_id,omitempty"`
	ConnectionName   string   `json:"connection_name"`
	AuthMode         string   `json:"auth_mode"`
	OperationID      string   `json:"operation_id,omitempty"`
	DurationMS       *int64   `json:"duration_ms,omitempty"`
	ToolName         string   `json:"tool_name"`
	Effect           string   `json:"effect"`
	Policy           string   `json:"policy"`
	ArgumentKeys     []string `json:"argument_keys"`
	ArgumentDigest   string   `json:"argument_digest"`
	ApprovalID       string   `json:"approval_id,omitempty"`
	ApprovalRevision int64    `json:"approval_revision,omitempty"`
	ApprovalStatus   string   `json:"approval_status,omitempty"`
	CanApprove       bool     `json:"can_approve"`
	ExpiresAt        int64    `json:"expires_at,omitempty"`
}

type ApprovalView struct {
	ToolView
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	RunID    string `json:"run_id"`
	AppID    string `json:"app_id"`
	RoleName string `json:"role_name"`
	Status   string `json:"status"`
	Origin   string `json:"origin,omitempty"`
}

type Decision struct {
	Remember         bool   `json:"remember,omitempty"`
	CommandID        string `json:"command_id"`
	ExpectedRevision int64  `json:"expected_revision"`
	Decision         string `json:"decision"`
}

type DecisionResult struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

func activeMember(tx *gorm.DB, workspace, user string) (bool, error) {
	if !validID(workspace) || !validID(user) {
		return false, ErrDenied
	}
	var roles []string
	if err := tx.Table("workspace_has_users AS m").Joins("JOIN users AS u ON u.id=m.user_id").
		Where("m.workspace_id=? AND m.user_id=? AND u.disabled_at IS NULL AND u.must_change_password=?", workspace, user, false).Pluck("m.role", &roles).Error; err != nil {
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
	default:
		return false, ErrDenied
	}
}

func canDecide(v ledger.Invocation, user string, admin bool) bool {
	return v.Policy == "confirm" && v.UserID == user || v.Policy == "admin" && admin
}

func toolView(v ledger.Invocation, user string, admin bool, now int64) *ToolView {
	out := &ToolView{ConnectionName: v.ConnectionName, AuthMode: v.AuthMode, ToolName: v.ToolName, Effect: v.Effect, Policy: v.Policy, ArgumentDigest: v.ArgumentDigest}
	if v.SkillPath != "" {
		out.SkillPath = v.SkillPath
		out.SkillScope = v.SkillScope
		out.SkillVersionID = v.ToolVersionID
	}
	_ = json.Unmarshal([]byte(v.ArgumentKeys), &out.ArgumentKeys)
	if v.DispatchState == NeedsReconciliation {
		out.OperationID = v.OperationID
	}
	if v.DispatchedAt != nil {
		end := v.UpdatedAt
		if v.DispatchState == rt.Dispatching {
			end = time.Now()
		}
		duration := max(int64(0), end.Sub(*v.DispatchedAt).Milliseconds())
		out.DurationMS = &duration
	}
	if v.Policy != "auto" {
		out.ApprovalID = v.StepID
		out.ApprovalRevision = v.Revision
		out.ApprovalStatus = v.Approval
		out.ExpiresAt = v.ExpiresAt
		out.CanApprove = v.Approval == rt.Pending && now < v.ExpiresAt && canDecide(v, user, admin)
	}
	return out
}

func stepTools(tx *gorm.DB, r model.Run, steps []model.Step) (map[string]*ToolView, error) {
	var ids []string
	for _, step := range steps {
		if step.Kind == mcpStep || step.Kind == runScript {
			ids = append(ids, step.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	admin, err := activeMember(tx, r.WorkspaceID, r.UserID)
	if err != nil {
		return nil, err
	}
	now, err := nowSeconds(tx)
	if err != nil {
		return nil, err
	}
	var rows []ledger.Invocation
	if err := tx.Where("engine=? AND workspace_id=? AND app_id=? AND user_id=? AND run_id=? AND step_id IN ?", engine, r.WorkspaceID, r.AppID, r.UserID, r.ID, ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) != len(ids) {
		return nil, ErrCheckpoint
	}
	views := make(map[string]*ToolView, len(rows))
	for _, v := range rows {
		views[v.StepID] = toolView(v, r.UserID, admin, now)
	}
	return views, nil
}

// The inbox never opens the owner's session or grants a reader access to it.
func (s *Service) Approvals(ctx context.Context, workspace, user string) ([]ApprovalView, error) {
	db := s.db.WithContext(ctx)
	admin, err := activeMember(db, workspace, user)
	if err != nil {
		return nil, err
	}
	now, err := nowSeconds(db)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ledger.Invocation `gorm:"embedded"`
		Origin            string
	}
	q := db.Table("tool_invocations AS i").Select("i.*, r.origin").
		Joins("JOIN harness_runs AS r ON r.id=i.run_id AND r.workspace_id=i.workspace_id AND r.app_id=i.app_id").
		Where("i.engine=? AND i.workspace_id=? AND i.approval=? AND i.expires_at>?", engine, workspace, rt.Pending, now).
		Where("(i.policy=? AND i.user_id=?) OR (i.policy=? AND ?)", "confirm", user, "admin", admin)
	if err = q.Order("i.expires_at,i.step_id").Find(&rows).Error; err != nil {
		return nil, err
	}
	items := []ApprovalView{}
	for _, row := range rows {
		v := row.Invocation
		if !canDecide(v, user, admin) {
			continue
		}
		item := ApprovalView{ToolView: *toolView(v, user, admin, now), ID: v.StepID, Revision: v.Revision, RunID: v.RunID, AppID: v.AppID, RoleName: v.RoleName, Status: v.Approval}
		if row.Origin == model.OriginAPI {
			item.Origin = model.OriginAPI
		}
		items = append(items, item)
	}
	return items, nil
}

// Lock the parent before the invocation, as in claim, settlement and control.
func lockApproval(tx *gorm.DB, workspace, id string) (model.Run, ledger.Invocation, error) {
	var r model.Run
	var v ledger.Invocation
	query := tx.Model(&ledger.Invocation{}).Select("run_id").Where("engine=? AND workspace_id=? AND step_id=?", engine, workspace, id)
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("workspace_id=? AND id IN (?) AND origin IN ?", workspace, query, []string{model.OriginDebug, model.OriginPlaza, model.OriginAPI}).Take(&r).Error
	if err == nil {
		// Expiry must still be able to close a pending request after the key
		// is deleted. Decide reauthorizes the issuer before accepting a decision.
		invocation := tx.Where("engine=? AND step_id=? AND run_id=? AND workspace_id=? AND app_id=?", engine, id, r.ID, workspace, r.AppID)
		if r.Origin != model.OriginAPI {
			invocation = invocation.Where("user_id=?", r.UserID)
		}
		err = invocation.Take(&v).Error
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = ErrDenied
	}
	return r, v, err
}

func closePending(tx *gorm.DB, r *model.Run, v ledger.Invocation, status, code string) error {
	if err := one(tx.Model(&ledger.Invocation{}).Where("step_id=? AND revision=? AND approval=?", v.StepID, v.Revision, rt.Pending).
		Updates(map[string]any{"approval": status, "dispatch_state": Failed, "revision": v.Revision + 1})); err != nil {
		return err
	}
	return failRun(tx, r, v.StepID, code)
}

func (s *Service) Decide(ctx context.Context, workspace, user, id string, d Decision) (DecisionResult, error) {
	if strings.HasPrefix(d.CommandID, apiDecisionPrefix) {
		return DecisionResult{}, ErrInvalid
	}
	return s.decide(ctx, workspace, user, id, d, nil)
}

func (s *Service) decide(ctx context.Context, workspace, user, id string, d Decision, target *apiApprovalTarget) (DecisionResult, error) {
	if !validID(workspace) || !validID(user) || !validID(id) || !validKey(d.CommandID) || d.ExpectedRevision < 1 || d.Decision != "approve" && d.Decision != "reject" {
		return DecisionResult{}, ErrInvalid
	}
	status := rt.Approved
	if d.Decision == "reject" {
		status = rt.Rejected
	}
	var changed bool
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r, v, err := lockApproval(tx, workspace, id)
		if err != nil {
			return err
		}
		// Check the caller and parent even on retries and expired decisions.
		// A key never inherits its issuer's administrator privileges.
		if target != nil {
			if err := target.check(tx, r, v, user); err != nil {
				return err
			}
		} else {
			admin, err := activeMember(tx, workspace, user)
			if err != nil {
				return err
			}
			if !canDecide(v, user, admin) {
				return ErrDenied
			}
		}
		if d.Remember && (v.SkillPath == "" || v.AuthMode != "personal" || status != rt.Approved) {
			return ErrInvalid
		}
		if v.CommandID != nil && *v.CommandID == d.CommandID && v.DecidedBy != nil && *v.DecidedBy == user && v.Approval == status && v.Remember == d.Remember && d.ExpectedRevision == 1 {
			return nil
		}
		if v.Approval != rt.Pending || v.Revision != d.ExpectedRevision || v.DispatchState != rt.Ready ||
			r.Status != Running && r.Status != Queued && r.Status != WaitingApproval && r.Status != Paused {
			return ErrConflict
		}
		now, err := nowSeconds(tx)
		if err != nil {
			return err
		}
		if v.ExpiresAt <= now {
			changed = true
			return closePending(tx, &r, v, rt.Expired, "approval_expired")
		}
		var step model.Step
		if err := tx.Where("id=? AND run_id=? AND status=?", id, r.ID, WaitingApproval).Take(&step).Error; err != nil {
			return err
		}
		var grant model.ScriptGrant
		err = authorizeInvocation(tx, r, v)
		if err == nil && status == rt.Approved {
			if step.Kind == runScript {
				grant, err = checkScript(tx, r, step, v)
			} else if _, err = invocationArgs(tx, r, step, v); err == nil {
				err = rt.Check(tx, v)
			}
		}
		if err != nil {
			if errors.Is(err, ErrDenied) || errors.Is(err, ErrCheckpoint) || errors.Is(err, mcp.ErrDenied) || errors.Is(err, mcp.ErrCredentialRequired) || errors.Is(err, mcp.ErrDisabled) {
				changed = true
				return closePending(tx, &r, v, rt.Revoked, errorCode(err))
			}
			return err
		}
		var prior int64
		if err := tx.Model(&ledger.Invocation{}).Where("decided_by=? AND command_id=?", user, d.CommandID).Count(&prior).Error; err != nil {
			return err
		}
		if prior > 0 {
			return ErrConflict
		}
		result := tx.Model(&ledger.Invocation{}).Where("step_id=? AND approval=? AND revision=?", id, rt.Pending, d.ExpectedRevision).
			Updates(map[string]any{"approval": status, "revision": v.Revision + 1, "remember": d.Remember, "command_id": d.CommandID, "decided_by": user})
		if result.Error != nil {
			var state interface{ SQLState() string }
			if errors.Is(result.Error, gorm.ErrDuplicatedKey) || errors.As(result.Error, &state) && state.SQLState() == "23505" {
				return ErrConflict
			}
		}
		if err := one(result); err != nil {
			return err
		}
		if d.Remember {
			if grant.ID == "" {
				return ErrDenied
			}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&grant).Error; err != nil {
				return err
			}
		}
		if status == rt.Rejected {
			return failRun(tx, &r, id, "approval_rejected")
		}
		if err := one(tx.Model(&model.Step{}).Where("id=? AND status=?", id, WaitingApproval).Update("status", Queued)); err != nil {
			return err
		}
		if err := enqueue(tx, step); err != nil {
			return err
		}
		next := r.Status
		if next == WaitingApproval {
			next = Queued
		}
		return advance(tx, &r, id, next, "approval.approved")
	})
	if err != nil {
		return DecisionResult{}, err
	}
	if changed {
		return DecisionResult{}, ErrConflict
	}
	return DecisionResult{ID: id, Status: status}, nil
}

// Waiting calls have no queue entry. The durable poller expires them even if
// all browsers have disconnected and the queue is offline.
func (s *Service) expireApproval(ctx context.Context) (bool, error) {
	db := s.db.WithContext(ctx)
	var due ledger.Invocation
	err := db.Select("workspace_id", "step_id").Where("engine=? AND approval=? AND expires_at*1000<="+clock(db), engine, rt.Pending).Order("expires_at").Take(&due).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, db.Transaction(func(tx *gorm.DB) error {
		r, v, err := lockApproval(tx, due.WorkspaceID, due.StepID)
		if err != nil || v.Approval != rt.Pending {
			return err
		}
		return closePending(tx, &r, v, rt.Expired, "approval_expired")
	})
}
