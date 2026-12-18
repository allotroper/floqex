package harness

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	model "github.com/allotroper/floqex/api/app/models/harness"
	ledger "github.com/allotroper/floqex/api/app/models/toolruntime"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/app/services/skills"
	rt "github.com/allotroper/floqex/api/app/services/toolruntime"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/allotroper/floqex/api/library/deepcore/sandbox"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// The immutable version covers all files. Bump this profile whenever sandbox
// capabilities, file visibility or the execution contract change.
func grantFor(r model.Run, g model.SkillGrant, path string) model.ScriptGrant {
	raw, _ := json.Marshal([]string{"python-stdlib-no-network-v1", r.WorkspaceID, r.UserID, r.AppID, g.Scope, g.Target, g.ID, g.SkillID, g.VersionID, path})
	return model.ScriptGrant{ID: fmt.Sprintf("%x", sha256.Sum256(raw)), WorkspaceID: r.WorkspaceID, UserID: r.UserID, SkillID: g.SkillID, GrantID: g.ID}
}

func remembered(tx *gorm.DB, grant model.ScriptGrant) (bool, error) {
	var row model.ScriptGrant
	err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Where(&grant).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (a *agentState) prepareScript(tx *gorm.DB, r model.Run, role cfg.Role, task, step string, slot int, c llm.Call, in skillInput, b skills.Binding, g *model.SkillGrant, skill skills.Resolved) (ledger.Invocation, error) {
	now, err := nowSeconds(tx)
	if err != nil {
		return ledger.Invocation{}, err
	}
	v := ledger.Invocation{
		Engine: engine, WorkspaceID: r.WorkspaceID, UserID: r.UserID, AppID: r.AppID,
		RunID: r.ID, TaskID: task, StepID: step, Slot: slot, Round: len(a.Tasks[task].History),
		RoleID: role.ID, RoleName: role.Name, ConnectionID: "0", ConnectionName: skill.Name, AuthMode: "service",
		ToolName: "运行技能脚本", ToolID: b.SkillID, ToolVersionID: b.VersionID,
		SkillPath: in.Path, SkillScope: skill.Scope, Policy: "confirm", Effect: ReadOnly, Approval: rt.Pending, ExpiresAt: now + 86400,
		DispatchState: rt.Ready, Revision: 1, ArgumentSalt: rand.Text(), ArgumentKeys: `["args"]`,
	}
	v.ArgumentDigest = rt.Digest(v.ArgumentSalt, c.Arguments)
	if g != nil {
		v.AuthMode = "personal"
		v.SkillScope = g.Scope
		ok, err := remembered(tx, grantFor(r, *g, in.Path))
		if err != nil {
			return v, err
		}
		if ok {
			v.Policy = "auto"
			v.Approval = "automatic"
			v.ExpiresAt = 0
		}
	}
	return v, nil
}

func checkScript(tx *gorm.DB, r model.Run, step model.Step, v ledger.Invocation) (model.ScriptGrant, error) {
	var grant model.ScriptGrant
	a, role, c, err := skillCall(tx, r, step)
	if err != nil {
		return grant, err
	}
	var in skillInput
	var input stepInput
	if decode([]byte(step.Input), &input) != nil || decode(c.Arguments, &in) != nil || v.Engine != engine || v.StepID != step.ID ||
		step.Kind != runScript || v.Effect != ReadOnly || v.RunID != r.ID || v.AppID != r.AppID || v.WorkspaceID != r.WorkspaceID || v.UserID != r.UserID ||
		v.RoleID != role.ID || input.Task != v.TaskID || input.Slot != v.Slot || len(a.Tasks[input.Task].History) != v.Round ||
		in.Path != v.SkillPath || in.ID != v.ToolID || rt.Digest(v.ArgumentSalt, c.Arguments) != v.ArgumentDigest {
		return grant, ErrCheckpoint
	}
	b, g := a.binding(role, in.ID)
	if b.VersionID != v.ToolVersionID || !loaded(a.Tasks[input.Task].History, b) {
		return grant, ErrDenied
	}
	items, err := skills.Inspect(tx, r.WorkspaceID, r.UserID, []skills.Binding{b}, g != nil)
	if err != nil {
		return grant, ErrDenied
	}
	if _, ok := items[0].Files[in.Path]; !ok {
		return grant, ErrDenied
	}
	if g == nil {
		if v.AuthMode != "service" || v.SkillScope != items[0].Scope || v.Policy != "confirm" || v.Remember {
			return grant, ErrDenied
		}
	} else {
		if v.AuthMode != "personal" || v.SkillScope != g.Scope {
			return grant, ErrDenied
		}
		grant = grantFor(r, *g, in.Path)
		if v.Policy == "auto" || v.Remember {
			ok, err := remembered(tx, grant)
			if err != nil {
				return grant, err
			}
			if !ok {
				return grant, ErrDenied
			}
		}
	}
	return grant, nil
}

func (s *Service) executeScript(ctx context.Context, l *lease, item skills.Resolved, in skillInput) (string, error) {
	code, ok := item.Files[in.Path]
	if !ok || code == "" {
		return "", ErrDenied
	}
	// Recheck after object retrieval, under the run lock. A stale lease or a
	// revoked remembered approval cannot dispatch a new sandbox request.
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r, v, err := lockApproval(tx, l.run.WorkspaceID, l.step.ID)
		if err != nil {
			return err
		}
		var n int64
		if err := l.owned(tx).Count(&n).Error; err != nil {
			return err
		}
		if n != 1 || r.Status != Running || r.ID != l.run.ID || r.Scope != l.run.Scope {
			return ErrLeaseLost
		}
		if err := authorizeRun(tx, r); err != nil {
			return err
		}
		if _, err := checkScript(tx, r, l.step, v); err != nil {
			return err
		}
		if !(v.Policy == "confirm" && v.Approval == rt.Approved && v.DecidedBy != nil && *v.DecidedBy == r.UserID ||
			v.Policy == "auto" && v.Approval == "automatic" && v.AuthMode == "personal") {
			return ErrDenied
		}
		return one(tx.Model(&ledger.Invocation{}).Where("step_id=? AND revision=? AND dispatch_state IN ?", l.step.ID, v.Revision, []string{rt.Ready, rt.Dispatching}).Updates(map[string]any{"operation_id": l.operation.ID, "dispatch_state": rt.Dispatching, "dispatched_at": time.Now().UTC()}))
	})
	if err != nil {
		return "", err
	}
	// Only versioned code from private storage reaches the configured isolated
	// runner. Model arguments cannot choose a runtime, command, mount or network.
	result, err := sandbox.Execute(ctx, sandbox.Request{Code: code, ArgsJSON: in.Args, Timeout: 30 * time.Second})
	if err != nil {
		return "", err
	}
	if len(result.ResultJSON) > 64<<10 {
		return "", sandbox.ErrOutputLimit
	}
	if !json.Valid(result.ResultJSON) {
		return "", sandbox.ErrExecution
	}
	return string(result.ResultJSON), nil
}
