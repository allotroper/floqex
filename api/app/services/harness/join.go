package harness

import (
	"encoding/json"
	"errors"

	model "github.com/allotroper/floqex/api/app/models/harness"
	msg "github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	"github.com/allotroper/floqex/api/app/services/filetools"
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
	if l.step.Kind == workflowStep {
		err = a.settleWorkflow(l, &session, in, status, output)
		if status != Succeeded {
			eventKind = "workflow.failed"
		}
	} else if status != Succeeded {
		// Only a model failure in a permitted child can be summarized as a
		// missing result. Never tolerate a revoked grant or invalid action.
		if t.Parent == "" || (r.ErrorCode != "model_error" && r.ErrorCode != "timeout") ||
			a.Config.FailurePolicy == "fail_fast" || (a.Config.FailurePolicy == "required" && role.Required) {
			return fail(r.ErrorCode)
		}
		t.Done = true
		a.Missing = append(a.Missing, role.Name)
		err = a.deliver(r.ID, &session, t.Parent, t.Slot, "该子任务执行失败，没有可用结果。请在最终回答中明确标注缺失项。", true)
		eventKind = "task.failed"
		r.ErrorCode = ""
	} else if l.step.Kind == mcpStep || skillStep(l.step.Kind) {
		var result string
		if json.Unmarshal(output, &result) != nil {
			return fail("invalid_checkpoint")
		}
		err = a.deliver(r.ID, &session, in.Task, in.Slot, result, false)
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
		if err = a.validateCalls(in.Task, role, turn, l.offeredFiles); err == nil {
			if edges := a.outgoing(role.ID); len(edges) > 0 && (len(turn.Calls) == 0 || turn.Calls[0].Name == handoff) {
				err = a.startHandoff(r.ID, in.Task, edges, turn)
			} else if len(turn.Calls) > 0 {
				err = a.dispatch(tx, *r, in.Task, turn, l.offeredMCP)
				eventKind = "tools.requested"
			} else {
				err = a.finishTask(r.ID, &session, in.Task, turn.Text)
				if t.Done && t.Parent != "" {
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
		case errors.Is(err, errWorkflowRejected):
			if a.Flows != nil {
				// Only the configured public field can leave the rejected response.
				state, e := a.encode()
				if e != nil {
					return fail("workflow_rejected")
				}
				if e := one(tx.Model(&model.AgentSession{}).Where("run_id=?", r.ID).Update("state", state)); e != nil {
					return e
				}
			}
			return fail("workflow_rejected")
		case errors.Is(err, errWorkflow), errors.Is(err, errWorkflowInput):
			return fail(errorCode(err))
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
			if err = chatMessage(tx, *r, session, msg.RoleAssistant, session.Answer, false); err != nil {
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

func (a *agentState) dispatch(tx *gorm.DB, r model.Run, id string, turn llm.Turn, offeredMCP []mcp.Binding) error {
	runID := r.ID
	parent := a.Tasks[id]
	turn.Results = make([]string, len(turn.Calls))
	parent.History = append(parent.History, turn)
	parent.Failures = 0
	for i, c := range turn.Calls {
		if isDelegation(c.Name) {
			edge, out, err := a.parseDelegation(parent.RoleID, c)
			if err != nil {
				return err
			}
			if err := a.beginDelegation(runID, id, i, edge, out); err != nil {
				return err
			}
			continue
		}
		if filetools.Is(c.Name) {
			a.FileCalls++
			a.Schema = a.attachmentSchema(a.Schema)
			if err := a.deliver(runID, nil, id, i, filetools.Pending, false); err != nil {
				return err
			}
			continue
		}
		childID := snowflake.GetStringID()
		switch c.Name {
		case viewImage, listImages:
			// These built-ins only touch rows under this run lock. Commit the
			// selection and the continuation together, even for mixed tool batches.
			a.ImageCalls++
			result, err := a.imageCall(tx, r, id, c)
			if err != nil {
				return err
			}
			if err = a.deliver(runID, nil, id, i, result, false); err != nil {
				return err
			}
			continue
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
			roleID := "temp:" + childID
			a.Config.Roles = append(a.Config.Roles, cfg.Role{
				ID: roleID, Name: temp.Name, Prompt: temp.Prompt, Required: true,
				ProviderID: role.ProviderID, ModelID: role.ModelID, ModelParams: role.ModelParams, TimeoutSeconds: role.TimeoutSeconds,
			})
			a.Tasks[childID] = &agentTask{RoleID: roleID, Parent: id, Query: temp.Task, Depth: parent.Depth + 1, Slot: i}
			if err := a.beginTask(runID, childID, temp.Task); err != nil {
				return err
			}
		default:
			role, _ := a.role(parent.RoleID)
			if b, ok := workflowTool(role, c.Name); ok {
				if err := a.scheduleWorkflow(runID, id, "tool", b, i); err != nil {
					return err
				}
				continue
			}
			if err := a.planMCP(tx, r, id, childID, i, c, offeredMCP); err != nil {
				return err
			}
			continue
		}
	}
	return nil
}

func (a *agentState) deliver(runID string, session *model.AgentSession, id string, slot int, result string, failed bool) error {
	t := a.Tasks[id]
	if t == nil || t.Done || result == "" {
		return ErrCheckpoint
	}
	if t.Flow != nil && t.Flow.HandoffResults != nil {
		return a.collectHandoff(runID, session, id, slot, result, failed)
	}
	if len(t.History) == 0 {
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
		return a.failBranch(runID, session, t)
	}
	return a.scheduleTurn(runID, id, "")
}

func (a *agentState) failBranch(runID string, session *model.AgentSession, t *agentTask) error {
	// A branch without any usable result fails at its own boundary. A
	// parent may still have independent successful siblings to deliver.
	role, ok := a.role(t.RoleID)
	if !ok || t.Parent == "" || a.Config.FailurePolicy == "fail_fast" ||
		(a.Config.FailurePolicy == "required" && role.Required) {
		return errModel
	}
	t.Done = true
	a.Missing = append(a.Missing, role.Name)
	return a.deliver(runID, session, t.Parent, t.Slot, "该分支没有可用结果，请注明缺失项。", true)
}
