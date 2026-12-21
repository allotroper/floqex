package harness

import (
	"encoding/json"
	"errors"
	"strings"

	model "github.com/allotroper/floqex/api/app/models/harness"
	msg "github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/app/services/mcp"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
)

// settleAgent runs under the run row lock after fencing the step. A completion
// commits its receipt, all resulting claims, and any final chat message together.
func settleAgent(tx *gorm.DB, l *lease, status string, output json.RawMessage) error {
	r := &l.run
	fail := func(code string) error {
		return failRun(tx, r, l.step.ID, code)
	}
	if status == NeedsReconciliation {
		return fail("write_unconfirmed")
	}
	session, a, err := loadState(tx, r.ID)
	if errors.Is(err, ErrCheckpoint) {
		return fail("invalid_checkpoint")
	}
	if err != nil {
		return err
	}
	if err = a.checkReferences(tx, r.Scope); err != nil {
		if errors.Is(err, ErrDenied) {
			return fail("access_denied")
		}
		return err
	}
	var in stepInput
	if decode([]byte(l.step.Input), &in) != nil || a.Tasks[in.Task] == nil {
		return fail("invalid_checkpoint")
	}
	t := a.Tasks[in.Task]
	role, ok := a.role(t.RoleID)
	if !ok {
		return fail("invalid_checkpoint")
	}
	eventKind := "step.succeeded"
	if status != Succeeded {
		// Only a model failure in a permitted child can be summarized as a
		// missing result. Never tolerate a revoked grant or invalid action.
		if t.Parent == "" || (r.ErrorCode != "model_error" && r.ErrorCode != "timeout") ||
			a.Config.FailurePolicy == "fail_fast" || (a.Config.FailurePolicy == "required" && role.Required) {
			return fail(r.ErrorCode)
		}
		t.Done = true
		a.Missing = append(a.Missing, role.Name)
		err = a.deliver(r.ID, t.Parent, t.Slot, "该子任务执行失败，没有可用结果。请在最终回答中明确标注缺失项。", true)
		eventKind = "task.failed"
		r.ErrorCode = ""
	} else if l.step.Kind == mcpStep || skillStep(l.step.Kind) {
		var result string
		if json.Unmarshal(output, &result) != nil {
			return fail("invalid_checkpoint")
		}
		err = a.deliver(r.ID, in.Task, in.Slot, result, false)
		eventKind = "mcp.completed"
		if skillStep(l.step.Kind) {
			eventKind = "skill.completed"
		}
	} else {
		var turn llm.Turn
		if json.Unmarshal(output, &turn) != nil {
			return fail("invalid_action")
		}
		// Another sibling may have consumed a reservation since generation.
		if err = a.validateCalls(in.Task, role, turn); err == nil {
			if len(turn.Calls) > 0 {
				err = a.dispatch(tx, *r, in.Task, turn)
				eventKind = "tools.requested"
			} else {
				t.Done = true
				if t.Parent == "" {
					session.Answer = turn.Text
					if len(a.Missing) > 0 {
						session.Answer += "\n\n部分任务未完成：" + strings.Join(a.Missing, "、")
					}
				} else {
					err = a.deliver(r.ID, t.Parent, t.Slot, turn.Text, false)
					eventKind = "task.completed"
				}
			}
		}
	}
	if err == nil {
		session.State, err = a.encode()
	}
	if err != nil {
		switch {
		case errors.Is(err, errSkill), errors.Is(err, ErrDenied), errors.Is(err, mcp.ErrCredentialRequired), errors.Is(err, mcp.ErrDenied), errors.Is(err, mcp.ErrDisabled), errors.Is(err, mcp.ErrInvalid):
			return fail(errorCode(err))
		case errors.Is(err, errBudget), errors.Is(err, errAction), errors.Is(err, ErrCheckpoint):
			return fail(errorCode(err))
		case errors.Is(err, errModel):
			return fail("model_error")
		default:
			return err
		}
	}
	if err = a.flush(tx); err != nil {
		return err
	}
	if err = one(tx.Model(&model.AgentSession{}).Where("run_id=?", r.ID).Updates(map[string]any{"state": session.State, "answer": session.Answer})); err != nil {
		return err
	}
	if session.Answer != "" {
		if r.Origin == model.OriginPlaza {
			if err = chatMessage(tx, *r, session, msg.RoleAssistant, session.Answer); err != nil {
				return err
			}
		}
		return advance(tx, r, l.step.ID, Succeeded, "run.succeeded")
	}
	next, err := activeStatus(tx, r.ID)
	if err != nil {
		return err
	}
	return advance(tx, r, l.step.ID, next, eventKind)
}

func (a *agentState) dispatch(tx *gorm.DB, r model.Run, id string, turn llm.Turn) error {
	runID := r.ID
	parent := a.Tasks[id]
	turn.Results = make([]string, len(turn.Calls))
	parent.History = append(parent.History, turn)
	parent.Failures = 0
	for i, c := range turn.Calls {
		var d delegation
		childID := snowflake.GetStringID()
		switch c.Name {
		case loadSkill, readSkill, runScript, createDraft:
			if err := a.planSkill(tx, r, id, childID, i, c); err != nil {
				return err
			}
			continue
		case "create_assistant":
			var temp temporary
			role, ok := a.role(parent.RoleID)
			if !ok || !role.AllowTemporary || decode(c.Arguments, &temp) != nil {
				return errAction
			}
			d.RoleID, d.Task = "temp:"+childID, temp.Task
			a.Config.Roles = append(a.Config.Roles, cfg.Role{
				ID: d.RoleID, Name: temp.Name, Prompt: temp.Prompt, Required: true,
				ProviderID: role.ProviderID, ModelID: role.ModelID, ModelParams: role.ModelParams, TimeoutSeconds: role.TimeoutSeconds,
			})
		case "delegate":
			if decode(c.Arguments, &d) != nil {
				return errAction
			}
		default:
			if err := a.planMCP(tx, r, id, childID, i, c); err != nil {
				return err
			}
			continue
		}
		a.Tasks[childID] = &agentTask{RoleID: d.RoleID, Parent: id, Query: d.Task, Depth: parent.Depth + 1, Slot: i}
		if err := a.scheduleTurn(runID, childID, PublicText(d.Task, true)); err != nil {
			return err
		}
	}
	return nil
}

func (a *agentState) deliver(runID, id string, slot int, result string, failed bool) error {
	t := a.Tasks[id]
	if t == nil || t.Done || len(t.History) == 0 || result == "" {
		return ErrCheckpoint
	}
	last := &t.History[len(t.History)-1]
	if slot < 0 || slot >= len(last.Results) || last.Results[slot] != "" {
		return ErrCheckpoint
	}
	last.Results[slot] = result
	if failed {
		t.Failures++
	}
	for _, v := range last.Results {
		if v == "" {
			return nil
		}
	}
	if t.Failures == len(last.Results) {
		// A branch without any usable result fails at its own boundary. A
		// parent may still have independent successful siblings to deliver.
		role, ok := a.role(t.RoleID)
		if !ok || t.Parent == "" || a.Config.FailurePolicy == "fail_fast" ||
			(a.Config.FailurePolicy == "required" && role.Required) {
			return errModel
		}
		t.Done = true
		a.Missing = append(a.Missing, role.Name)
		return a.deliver(runID, t.Parent, t.Slot, "该分支没有可用结果，请注明缺失项。", true)
	}
	return a.scheduleTurn(runID, id, "")
}
