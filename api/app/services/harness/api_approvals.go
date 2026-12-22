package harness

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	model "github.com/allotroper/floqex/api/app/models/harness"
	ledger "github.com/allotroper/floqex/api/app/models/toolruntime"
	"github.com/allotroper/floqex/api/app/services/apikey"
	rt "github.com/allotroper/floqex/api/app/services/toolruntime"
	"gorm.io/gorm"
)

var ErrAdminApproval = errors.New("harness: workspace administrator approval required")

// The ledger's command uniqueness is per member. Namespace key decisions so
// different integrations and the issuer's inbox cannot replay each other.
const apiDecisionPrefix = "api-key:"

type APIApproval struct {
	ApprovalID   string   `json:"approval_id"`
	Revision     int64    `json:"revision"`
	ToolName     string   `json:"tool_name"`
	Effect       string   `json:"effect"`
	Policy       string   `json:"policy"`
	ArgumentKeys []string `json:"argument_keys"`
	ExpiresAt    int64    `json:"expires_at"`
	CanApprove   bool     `json:"can_approve"`
}

func approvalIssuer(db *gorm.DB, scope model.Scope) (string, error) {
	p, err := apikey.AuthorizeApproval(db, scope.UserID, scope.WorkspaceID, scope.AppID)
	if errors.Is(err, apikey.ErrDenied) {
		return "", ErrDenied
	}
	return p.UserID, err
}

// submitAgent and apiOutput have already scoped the run to this key.
// A reader without confirmation permission can still see the run status.
func (s *Service) withApprovals(ctx context.Context, scope model.Scope, run APIResult) (APIResult, error) {
	if run.Status != WaitingApproval {
		return run, nil
	}
	db := s.db.WithContext(ctx)
	issuer, err := approvalIssuer(db, scope)
	if errors.Is(err, ErrDenied) {
		return run, nil
	}
	if err != nil {
		return APIResult{}, err
	}
	var rows []ledger.Invocation
	err = db.Table("tool_invocations AS i").
		Select("i.step_id, i.revision, i.tool_name, i.effect, i.policy, i.argument_keys, i.expires_at").
		Joins("JOIN harness_steps AS t ON t.id=i.step_id AND t.run_id=i.run_id").
		Where("i.engine=? AND i.workspace_id=? AND i.app_id=? AND i.run_id=? AND i.user_id=?", engine, scope.WorkspaceID, scope.AppID, run.RunID, issuer).
		Where("t.kind=? AND t.status=? AND i.auth_mode=? AND i.policy IN ?", mcpStep, WaitingApproval, "service", []string{"confirm", "admin"}).
		Where("i.approval=? AND i.dispatch_state=? AND i.expires_at*1000>"+clock(db), rt.Pending, rt.Ready).
		Order("i.expires_at, i.step_id").Find(&rows).Error
	if err != nil {
		return APIResult{}, err
	}
	for _, v := range rows {
		item := APIApproval{ApprovalID: v.StepID, Revision: v.Revision, ToolName: v.ToolName, Effect: v.Effect,
			Policy: v.Policy, ExpiresAt: v.ExpiresAt, CanApprove: v.Policy == "confirm"}
		if json.Unmarshal([]byte(v.ArgumentKeys), &item.ArgumentKeys) != nil || item.ArgumentKeys == nil {
			return APIResult{}, ErrCheckpoint
		}
		run.Approvals = append(run.Approvals, item)
	}
	return run, nil
}

type apiApprovalTarget struct {
	scope model.Scope
	runID string
}

func (target apiApprovalTarget) check(tx *gorm.DB, r model.Run, v ledger.Invocation, issuer string) error {
	if r.Origin != model.OriginAPI || r.Scope != target.scope || r.ID != target.runID ||
		v.UserID != issuer || v.AuthMode != "service" || v.SkillPath != "" {
		return ErrDenied
	}
	current, err := approvalIssuer(tx, r.Scope)
	if err != nil {
		return err
	}
	if current != issuer {
		return ErrDenied
	}
	if v.Policy == "admin" {
		return ErrAdminApproval
	}
	if v.Policy != "confirm" {
		return ErrDenied
	}
	return nil
}

func (s *Service) DecideAPI(ctx context.Context, p apikey.Principal, appID, runID, id string, d Decision) (DecisionResult, error) {
	if !validID(runID) || !validID(id) {
		return DecisionResult{}, ErrDenied
	}
	if d.Remember || !validKey(d.CommandID) {
		return DecisionResult{}, ErrInvalid
	}
	target := apiApprovalTarget{
		scope: model.Scope{WorkspaceID: p.WorkspaceID, AppID: appID, UserID: p.KeyID},
		runID: runID,
	}
	d.CommandID = fmt.Sprintf("%s%s:%x", apiDecisionPrefix, p.KeyID, sha256.Sum256([]byte(d.CommandID)))
	return s.decide(ctx, p.WorkspaceID, p.UserID, id, d, &target)
}
