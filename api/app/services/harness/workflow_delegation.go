package harness

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	wf "github.com/allotroper/floqex/api/app/services/workflowruntime"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
)

const branchPrefix = "branch_"

func isDelegation(name string) bool {
	return name == "delegate" || strings.HasPrefix(name, branchPrefix)
}

// A distinct tool per branch keeps required fields local to the selected
// chain. A caller can't choose a destination by supplying a role ID.
func branchAlias(edge cfg.Delegation) string {
	digest := sha256.Sum256([]byte(edge.From + "\x00" + edge.To))
	return fmt.Sprintf("%s%x", branchPrefix, digest[:12])
}

func taskSchema(description string, fields []wf.Field, bindings []cfg.WorkflowBinding) json.RawMessage {
	required := []string{"task"}
	if len(fields) > 0 {
		required = append(required, "inputs")
	}
	schema, _ := json.Marshal(map[string]any{
		"type": "object", "additionalProperties": false, "required": required,
		"properties": map[string]any{
			"task":   map[string]string{"type": "string", "description": description},
			"inputs": argumentSchema(fields, bindings),
		},
	})
	return schema
}

func (a *agentState) branchTool(edge cfg.Delegation, target cfg.Role) llm.Tool {
	images, docs := target.ReceiveImages, target.ReceiveDocuments
	names := make([]string, 0, len(edge.Workflows))
	for _, b := range edge.Workflows {
		names = append(names, b.Name)
		images = images || b.ForwardImages
		docs = docs || b.ForwardDocuments
	}
	if images && len(a.CurrentImages) > 0 {
		edge.Description += " 分支可查看本轮图片。"
	}
	if docs && len(a.CurrentDocuments) > 0 {
		edge.Description += " 分支可阅读本轮文档。"
	}
	fields := cfg.HandoffArguments(edge.Workflows, a.Flows.Specs)
	return llm.Tool{
		Name:        branchAlias(edge),
		Description: strings.TrimSpace("按需依次执行 " + strings.Join(names, " → ") + "，通过后交给" + target.Name + "处理，结果返回当前角色。 " + edge.Description),
		Schema:      taskSchema("要交给这条分支处理的任务正文。", fields, edge.Workflows),
	}
}

func (a *agentState) parseDelegation(from string, c llm.Call) (cfg.Delegation, handoffOutput, error) {
	var out handoffOutput
	var direct struct {
		RoleID string `json:"role_id"`
		Task   string `json:"task"`
	}
	if c.Name == "delegate" && decode(c.Arguments, &direct) != nil {
		return cfg.Delegation{}, out, errAction
	}
	for _, edge := range a.Config.Delegations {
		if edge.From != from || edge.Automatic() {
			continue
		}
		if len(edge.Workflows) == 0 {
			if c.Name != "delegate" || edge.To != direct.RoleID {
				continue
			}
			out.Task = direct.Task
		} else {
			if c.Name != branchAlias(edge) {
				continue
			}
			if decode(c.Arguments, &out) != nil {
				return edge, out, errAction
			}
			out.Task = PublicText(out.Task, true)
			fields := cfg.HandoffArguments(edge.Workflows, a.Flows.Specs)
			if len(fields) > 0 && out.Inputs == nil || wf.ValidateInputs(wf.Spec{Inputs: fields}, out.Inputs) != nil {
				return edge, out, errWorkflowInput
			}
		}
		if strings.TrimSpace(out.Task) == "" || strings.ContainsRune(out.Task, 0) || len(out.Task) > 16<<10 {
			return edge, out, errAction
		}
		return edge, out, nil
	}
	return cfg.Delegation{}, out, errAction
}
