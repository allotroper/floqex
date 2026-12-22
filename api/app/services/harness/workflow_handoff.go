package harness

import (
	"strings"

	model "github.com/allotroper/floqex/api/app/models/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	wf "github.com/allotroper/floqex/api/app/services/workflowruntime"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/allotroper/floqex/api/library/snowflake"
)

// A fixed edge consumes the source's completed output. Its destination
// cannot also be selected through the discretionary delegate tool.
const handoff = "handoff"

type handoffOutput struct {
	Task   string         `json:"task"`
	Inputs map[string]any `json:"inputs"`
}

type handoffResult struct {
	Done   bool
	Answer string
}

func (a *agentState) outgoing(from string) []cfg.Delegation {
	var edges []cfg.Delegation
	for _, edge := range a.Config.Delegations {
		if edge.From == from && edge.Automatic() {
			edges = append(edges, edge)
		}
	}
	return edges
}

func (a *agentState) incoming(t *agentTask) []cfg.WorkflowBinding {
	if parent := a.Tasks[t.Parent]; parent != nil {
		for _, edge := range a.Config.Delegations {
			if edge.From == parent.RoleID && edge.To == t.RoleID {
				return edge.Workflows
			}
		}
	}
	return nil
}

func (a *agentState) handoffFields(edges []cfg.Delegation) ([]wf.Field, []cfg.WorkflowBinding) {
	if len(edges) == 0 {
		return nil, nil
	}
	var list []cfg.WorkflowBinding
	for _, edge := range edges {
		list = append(list, edge.Workflows...)
	}
	return cfg.HandoffArguments(list, a.Flows.Specs), list
}

// This is a terminal, structured output, not a model-selected workflow.
// The scheduler alone chooses all destinations, gate versions and ordering.
func (a *agentState) attachHandoff(req *llm.Request, roleID string) {
	fields, bindings := a.handoffFields(a.outgoing(roleID))
	if len(fields) == 0 {
		return
	}
	req.Tools = append(req.Tools, llm.Tool{
		Name:        handoff,
		Description: "提交本角色的最终结果和结构化参数。系统会依次执行连线上的工作流，全部通过后再交给下游角色。",
		Schema:      taskSchema("本角色完成的正文，供后续节点处理。", fields, bindings),
	})
	req.System += "\n\n完成本角色的任务后，单独调用 handoff 提交一次最终结果。把正文放入 task，按字段说明提供 inputs，不能用正文代替必填字段。只有所有字段均为选填且没有参数要传时，才可以直接输出正文。"
}

func (a *agentState) parseHandoff(edges []cfg.Delegation, turn llm.Turn) (handoffOutput, error) {
	fields, _ := a.handoffFields(edges)
	out := handoffOutput{Task: turn.Text}
	if len(turn.Calls) > 0 {
		out = handoffOutput{}
		if len(fields) == 0 || len(turn.Calls) != 1 || turn.Calls[0].Name != handoff ||
			decode(turn.Calls[0].Arguments, &out) != nil || out.Inputs == nil {
			return out, errAction
		}
	}
	out.Task = PublicText(out.Task, true)
	if strings.TrimSpace(out.Task) == "" || strings.ContainsRune(out.Task, 0) ||
		wf.ValidateInputs(wf.Spec{Inputs: fields}, out.Inputs) != nil {
		return out, errWorkflowInput
	}
	return out, nil
}

func (a *agentState) startHandoff(runID, id string, edges []cfg.Delegation, turn llm.Turn) error {
	parent := a.Tasks[id]
	if parent.Flow == nil || parent.Done || parent.Flow.Finalizing || parent.Flow.HandoffResults != nil {
		return ErrCheckpoint
	}
	if len(a.Tasks)-1+len(edges) > a.Config.Limits.MaxChildren || parent.Depth >= a.Config.Limits.MaxDepth {
		return errBudget
	}
	out, err := a.parseHandoff(edges, turn)
	if err != nil {
		return err
	}
	parent.Flow.HandoffResults = make([]handoffResult, len(edges))
	for i, edge := range edges {
		if err := a.beginDelegation(runID, id, i, edge, out); err != nil {
			return err
		}
	}
	return nil
}

// Both automatic and selected branches create a normal task. Its own cursor
// consumes the incoming edge before any role preprocessor or model request.
func (a *agentState) beginDelegation(runID, id string, slot int, edge cfg.Delegation, out handoffOutput) error {
	if _, ok := a.role(edge.To); !ok {
		return ErrCheckpoint
	}
	childID := snowflake.GetStringID()
	child := &agentTask{RoleID: edge.To, Parent: id, Query: out.Task, Depth: a.Tasks[id].Depth + 1, Slot: slot}
	a.Tasks[childID] = child
	if err := a.beginTask(runID, childID, out.Task); err != nil {
		return err
	}
	if len(out.Inputs) == 0 || len(edge.Workflows) == 0 {
		return nil
	}
	// Automatic branches share the parent's output contract. Pass only
	// the fields each destination actually declared.
	for _, field := range cfg.HandoffArguments(edge.Workflows, a.Flows.Specs) {
		if value, ok := out.Inputs[field.Name]; ok {
			if child.Flow.HandoffInputs == nil {
				child.Flow.HandoffInputs = map[string]any{}
			}
			child.Flow.HandoffInputs[field.Name] = value
		}
	}
	return nil
}

// Keep branch order stable even if children finish out of order. The source
// does not run another model round and its postprocessors still run once.
func (a *agentState) collectHandoff(runID string, session *model.AgentSession, id string, slot int, answer string, failed bool) error {
	parent := a.Tasks[id]
	results := parent.Flow.HandoffResults
	if slot < 0 || slot >= len(results) || results[slot].Done {
		return ErrCheckpoint
	}
	results[slot].Done = true
	if !failed {
		results[slot].Answer = answer
	}
	var answers []string
	for _, result := range results {
		if !result.Done {
			return nil
		}
		if result.Answer != "" {
			answers = append(answers, result.Answer)
		}
	}
	parent.Flow.HandoffResults = nil
	if len(answers) == 0 {
		return a.failBranch(runID, session, parent)
	}
	return a.finishTask(runID, session, id, strings.Join(answers, "\n\n"))
}

// Reserve fixed descendants before any workflow with side effects can run.
// The graph is acyclic. A shared destination consumes one task per path.
func (a *agentState) reserveHandoffs(roleID string, depth int, steps, children *int) error {
	for _, edge := range a.outgoing(roleID) {
		target, ok := a.role(edge.To)
		if !ok {
			return ErrCheckpoint
		}
		*steps += len(edge.Workflows) + len(target.Workflows.Pre) + 1 + len(target.Workflows.Post)
		(*children)++
		if depth >= a.Config.Limits.MaxDepth || *children > a.Config.Limits.MaxChildren || *steps > a.Config.Limits.MaxSteps || *steps > 64 {
			return errBudget
		}
		if err := a.reserveHandoffs(edge.To, depth+1, steps, children); err != nil {
			return err
		}
	}
	return nil
}
