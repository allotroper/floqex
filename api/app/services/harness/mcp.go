package harness

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	model "github.com/allotroper/floqex/api/app/models/harness"
	ledger "github.com/allotroper/floqex/api/app/models/toolruntime"
	"github.com/allotroper/floqex/api/app/services/mcp"
	rt "github.com/allotroper/floqex/api/app/services/toolruntime"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	mcpStep         = "mcp.call"
	WaitingApproval = "waiting_approval"
	engine          = "harness"
)

func nowSeconds(tx *gorm.DB) (int64, error) {
	var ms int64
	err := tx.Raw("SELECT " + clock(tx)).Scan(&ms).Error
	return ms / 1000, err
}

// All calls are prepared in memory. No step, invocation or outbox entry is
// persisted until the complete round validates and fits in its checkpoint.
func (a *agentState) planMCP(tx *gorm.DB, r model.Run, task, step string, slot int, c llm.Call, offered []mcp.Binding) error {
	parent := a.Tasks[task]
	role, ok := a.role(parent.RoleID)
	if !ok {
		return errAction
	}
	now, err := nowSeconds(tx)
	if err != nil {
		return err
	}
	// API runs and conversations belong to the key. The tool invocation and
	// any confirmation belong to its issuer, never to a user matching the key ID.
	member := r.Scope
	if r.Origin == model.OriginAPI {
		member, err = authorizeMember(tx, r)
		if err != nil {
			return err
		}
	}
	origin := rt.Origin{
		Engine: engine, WorkspaceID: r.WorkspaceID, UserID: member.UserID, AppID: r.AppID,
		RunID: r.ID, TaskID: task, StepID: step, RoleID: role.ID, RoleName: role.Name,
		Round: len(parent.History), Slot: slot, ServiceOnly: r.Origin == model.OriginAPI,
	}
	v, err := rt.Prepare(tx, origin, offered, c.Name, c.Arguments, now)
	if err != nil {
		return err
	}
	status := Queued
	if v.Approval == rt.Pending {
		status = WaitingApproval
	}
	in := stepInput{Task: task, Slot: slot}
	// Existing checkpoints keep the admission-time version on the role.
	// Record a subsequent change on this call, never on the shared role.
	if !slices.Contains(role.MCPBindings, rt.Binding(v)) {
		if !slices.ContainsFunc(role.MCPBindings, func(b mcp.Binding) bool { return b.Latest() == rt.Binding(v).Latest() }) {
			return ErrDenied
		}
		in.MCPVersionID = v.ToolVersionID
	}
	data, _ := json.Marshal(in)
	a.pending = append(a.pending, model.Step{ID: step, RunID: r.ID, Position: a.Steps, Kind: mcpStep, Effect: v.Effect, Input: string(data), Status: status})
	a.invocations = append(a.invocations, v)
	a.Steps++
	return nil
}

// Recheck the run authority and its recorded tool principal before accepting
// a decision, discovering tools, and reserving a dispatch.
func authorizeInvocation(tx *gorm.DB, r model.Run, v ledger.Invocation) error {
	if r.Origin == model.OriginAPI && (v.AuthMode != "service" || v.SkillPath != "") {
		return ErrDenied
	}
	// A workspace member's decision is independent of the key's approval
	// grant. For key decisions, check that grant again at dispatch.
	if r.Origin == model.OriginAPI && v.CommandID != nil && strings.HasPrefix(*v.CommandID, apiDecisionPrefix) {
		if v.Policy != "confirm" || !strings.HasPrefix(*v.CommandID, apiDecisionPrefix+r.UserID+":") {
			return ErrDenied
		}
		issuer, err := approvalIssuer(tx, r.Scope)
		if err == nil && issuer != v.UserID {
			return ErrDenied
		}
		return err
	}
	member, err := authorizeMember(tx, r)
	if err == nil && v.UserID != member.UserID {
		return ErrDenied
	}
	return err
}

func invocationArgs(tx *gorm.DB, r model.Run, step model.Step, v ledger.Invocation) (json.RawMessage, error) {
	var in stepInput
	if v.Engine != engine || v.RunID != r.ID || v.WorkspaceID != r.WorkspaceID || v.AppID != r.AppID ||
		step.Kind != mcpStep || step.Effect != v.Effect || step.ID != v.StepID || step.RunID != r.ID ||
		decode([]byte(step.Input), &in) != nil || in.Task != v.TaskID || in.Slot != v.Slot {
		return nil, ErrCheckpoint
	}
	_, a, err := loadState(tx, r.ID)
	if err != nil {
		return nil, err
	}
	if err = a.checkReferences(tx, r.Scope); err != nil {
		return nil, err
	}
	t := a.Tasks[in.Task]
	role, ok := a.role(v.RoleID)
	if !ok || t == nil || t.Done || t.RoleID != role.ID || v.Round < 1 || len(t.History) != v.Round {
		return nil, ErrCheckpoint
	}
	if !slices.ContainsFunc(role.MCPBindings, func(b mcp.Binding) bool {
		if in.MCPVersionID != "" {
			b.ToolVersionID = in.MCPVersionID
		}
		return b == rt.Binding(v)
	}) {
		return nil, ErrCheckpoint
	}
	turn := t.History[v.Round-1]
	if v.Slot < 0 || v.Slot >= len(turn.Calls) || len(turn.Calls) != len(turn.Results) || turn.Results[v.Slot] != "" || turn.Calls[v.Slot].Name != rt.Alias(rt.Binding(v)) {
		return nil, ErrCheckpoint
	}
	return turn.Calls[v.Slot].Arguments, nil
}

func (s *Service) executeMCP(ctx context.Context, l *lease) (string, json.RawMessage, error) {
	var v ledger.Invocation
	db := s.db.WithContext(ctx)
	if err := db.Where("step_id=? AND run_id=?", l.step.ID, l.run.ID).Take(&v).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Failed, nil, ErrCheckpoint
		}
		return "", nil, err
	}
	if v.DispatchState == rt.Dispatching && l.step.Effect == ExternalWrite {
		return NeedsReconciliation, nil, rt.ErrUnconfirmed
	}
	if err := authorizeInvocation(db, l.run, v); err != nil {
		if errors.Is(err, ErrDenied) {
			return Failed, nil, err
		}
		return "", nil, err
	}
	if l.step.LeaseEpoch > 3 {
		var expired int64
		if err := db.Model(&model.Attempt{}).Where("step_id=? AND status=?", l.step.ID, "expired").Count(&expired).Error; err != nil {
			return "", nil, err
		}
		if expired >= 3 {
			return Failed, nil, errBudget
		}
	}
	args, err := invocationArgs(db, l.run, l.step, v)
	if err != nil {
		return Failed, nil, err
	}
	result, err := rt.Execute(ctx, db, v, l.operation.ID, args, func(tx *gorm.DB) error {
		var r model.Run
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", l.run.ID).Take(&r).Error; err != nil {
			return err
		}
		var n int64
		if err := l.owned(tx).Count(&n).Error; err != nil {
			return err
		}
		if n != 1 || r.Status != Running || r.Scope != l.run.Scope {
			return ErrLeaseLost
		}
		if err := authorizeInvocation(tx, r, v); err != nil {
			return err
		}
		if v.Policy == "admin" {
			if v.DecidedBy == nil {
				return ErrDenied
			}
			admin, err := activeMember(tx, r.WorkspaceID, *v.DecidedBy)
			if err != nil {
				return err
			}
			if !admin {
				return ErrDenied
			}
		}
		if v.Policy == "confirm" && (v.DecidedBy == nil || *v.DecidedBy != v.UserID) {
			return ErrDenied
		}
		_, err := invocationArgs(tx, r, l.step, v)
		return err
	})
	if err != nil {
		if errors.Is(err, ErrLeaseLost) || errors.Is(err, mcp.ErrConflict) {
			return "", nil, err
		}
		receipt := mcpFailureReceipt(l.run, err)
		if errors.Is(err, rt.ErrUnconfirmed) || v.Effect == ExternalWrite && errors.Is(err, mcp.ErrUpstream) {
			return NeedsReconciliation, receipt, err
		}
		return Failed, receipt, err
	}
	if result == "" {
		result = "工具执行成功，无返回内容。"
	}
	output, err := json.Marshal(result)
	if err != nil || len(output) > 256<<10 {
		if v.Effect == ExternalWrite {
			return NeedsReconciliation, nil, errBudget
		}
		return Failed, nil, errBudget
	}
	return Succeeded, output, nil
}

func completeInvocation(tx *gorm.DB, l *lease, status string) error {
	return one(tx.Model(&ledger.Invocation{}).Where("step_id=? AND run_id=? AND engine=? AND dispatch_state IN ?", l.step.ID, l.run.ID, engine, []string{rt.Ready, rt.Dispatching}).Updates(map[string]any{"dispatch_state": status, "operation_id": l.operation.ID}))
}

func activeStatus(tx *gorm.DB, id string) (string, error) {
	var statuses []string
	if err := tx.Model(&model.Step{}).Where("run_id=? AND status IN ?", id, []string{Running, Queued, WaitingApproval}).Distinct("status").Pluck("status", &statuses).Error; err != nil {
		return "", err
	}
	for _, s := range []string{Running, Queued, WaitingApproval} {
		if slices.Contains(statuses, s) {
			return s, nil
		}
	}
	return "", ErrCheckpoint
}

func failRun(tx *gorm.DB, r *model.Run, stepID, code string) error {
	uncertain, err := interruptSteps(tx, r.ID, Canceled)
	if err != nil {
		return err
	}
	status := Failed
	if uncertain || code == "write_unconfirmed" {
		status = NeedsReconciliation
		code = "write_unconfirmed"
	}
	r.ErrorCode = code
	return advance(tx, r, stepID, status, "run."+status)
}

// An interrupted write may already be committed remotely. Fence its worker
// and all siblings in this transaction, without making the write claimable.
func interruptSteps(tx *gorm.DB, id, action string) (bool, error) {
	var writes []string
	if err := tx.Model(&ledger.Invocation{}).Where("engine=? AND run_id=? AND effect=? AND dispatch_state=?", engine, id, ExternalWrite, rt.Dispatching).Pluck("step_id", &writes).Error; err != nil {
		return false, err
	}
	var workflowWrites []string
	if err := tx.Table("harness_operations AS op").Joins("JOIN harness_steps AS s ON s.id=op.step_id").
		Where("s.run_id=? AND s.kind=? AND s.effect=? AND op.status=? AND op.receipt=?", id, workflowStep, ExternalWrite, Running, workflowDispatched).Pluck("op.step_id", &workflowWrites).Error; err != nil {
		return false, err
	}
	writes = append(writes, workflowWrites...)
	uncertain := len(writes) > 0
	if uncertain {
		action = Canceled
		for _, row := range []any{&model.Attempt{}, &model.Operation{}} {
			if err := tx.Model(row).Where("step_id IN ? AND status=?", writes, Running).Update("status", NeedsReconciliation).Error; err != nil {
				return false, err
			}
		}
		if err := tx.Model(&ledger.Invocation{}).Where("step_id IN ?", writes).Update("dispatch_state", NeedsReconciliation).Error; err != nil {
			return false, err
		}
		if err := tx.Model(&model.Step{}).Where("run_id=? AND id IN ?", id, writes).Updates(map[string]any{"status": NeedsReconciliation, "lease_owner": "", "lease_until": 0}).Error; err != nil {
			return false, err
		}
	}
	active := []string{Running, Queued}
	next := Queued
	if action == Canceled {
		active = append(active, WaitingApproval)
		next = Canceled
		if err := tx.Model(&ledger.Invocation{}).Where("engine=? AND run_id=? AND dispatch_state IN ?", engine, id, []string{rt.Ready, rt.Dispatching}).
			Updates(map[string]any{"dispatch_state": Canceled, "approval": gorm.Expr("CASE WHEN approval=? THEN ? ELSE approval END", rt.Pending, rt.Revoked), "revision": gorm.Expr("revision+1")}).Error; err != nil {
			return false, err
		}
	}
	steps := tx.Model(&model.Step{}).Select("id").Where("run_id=? AND status IN ?", id, active)
	if err := tx.Model(&model.Attempt{}).Where("step_id IN (?) AND status=?", steps, Running).Update("status", action).Error; err != nil {
		return false, err
	}
	if next == Canceled {
		if err := tx.Model(&model.Operation{}).Where("step_id IN (?) AND status=?", steps, Running).Update("status", Canceled).Error; err != nil {
			return false, err
		}
	}
	return uncertain, tx.Model(&model.Step{}).Where("run_id=? AND status IN ?", id, active).Updates(map[string]any{"status": next, "lease_until": 0, "lease_owner": "", "public_text": "", "public_thinking": ""}).Error
}
