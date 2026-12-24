package harness

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	model "github.com/allotroper/floqex/api/app/models/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	wf "github.com/allotroper/floqex/api/app/services/workflowruntime"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"gorm.io/gorm"
)

const workflowStep = "workflow"

var (
	errWorkflow         = errors.New("harness: workflow execution failed")
	errWorkflowInput    = errors.New("harness: missing or invalid workflow input")
	errWorkflowRejected = errors.New("harness: workflow rejected the task")
)

// A missing plan denotes an old checkpoint or a run without workflows or automatic transitions.
// Resuming a task never consults a newer draft to discover more steps.
type workflowPlan struct {
	Specs         map[string]wf.Spec
	SkillVersions map[string]string
	Manual        *cfg.WorkflowChoice
	Private       bool
	Reused        string
	Rejected      string
	Reason        string
}

func (a *agentState) privateTurns() bool { return a.Flows != nil && a.Flows.Private }

func (a *agentState) chooseWorkflow(choice *cfg.WorkflowChoice, origin string) error {
	menu := a.Config.Workflows.Manual
	a.Config.Workflows.Manual = nil
	if choice == nil {
		return nil
	}
	if origin == model.OriginAPI {
		return ErrDenied
	}
	for _, b := range menu {
		if b.ID != choice.BindingID {
			continue
		}
		v := *choice
		if v.Mode == "" {
			v.Mode = b.Mode
		}
		if v.Mode != "agent" && v.Mode != "direct" || v.Mode != b.Mode && !b.AllowSwitch {
			return ErrInvalid
		}
		raw, err := json.Marshal(v.Inputs)
		if err != nil || len(raw) > 32<<10 {
			return ErrInvalid
		}
		a.Config.Workflows.Manual = []cfg.WorkflowBinding{b}
		a.Flows = &workflowPlan{Manual: &v}
		return nil
	}
	return ErrDenied
}

func (a *agentState) pinTeamWorkflows(tx *gorm.DB, scope model.Scope, team *cfg.Config, latest map[string]string) error {
	// A referenced team must see the same floating version even when a
	// concurrent publish completes while its aliases are being expanded.
	for _, b := range team.WorkflowBindings() {
		if v := latest[b.AppID]; b.FollowLatest && v != "" {
			b.FollowLatest = false
			b.VersionID = v
		}
	}
	if err := cfg.PinWorkflows(tx, scope.WorkspaceID, team); err != nil {
		return err
	}
	for _, b := range team.WorkflowBindings() {
		if b.FollowLatest {
			latest[b.AppID] = b.VersionID
		}
		if a.Flows == nil {
			a.Flows = &workflowPlan{}
		}
		p := a.Flows
		if p.Specs == nil {
			p.Specs = map[string]wf.Spec{}
			p.SkillVersions = map[string]string{}
		}
		// A child assignment can quote earlier draft text. Keep all previews
		// private while a postprocessor controls what may be delivered.
		switch b.Mode {
		case "review", "replace", "append", "keep":
			p.Private = true
		}
		if _, ok := p.Specs[b.VersionID]; ok {
			continue
		}
		spec, err := wf.Inspect(tx, scope.WorkspaceID, b.AppID, b.VersionID)
		if err != nil || spec.VersionID == "" || spec.VersionID != b.VersionID || spec.AppID != b.AppID {
			return cfg.ErrInvalid
		}
		if err = wf.PinSkills(tx, scope.WorkspaceID, b.AppID, b.VersionID, scope.UserID, p.SkillVersions); err != nil {
			return cfg.ErrInvalid
		}
		p.Specs[b.VersionID] = spec
	}
	if len(team.Workflows.Manual) > 0 {
		if a.Flows.Manual == nil || a.validateArguments(team.Workflows.Manual[0], a.Flows.Manual.Inputs) != nil {
			return ErrInvalid
		}
	}
	return nil
}

func workflowAlias(b cfg.WorkflowBinding) string {
	// Bind aliases to the immutable binding ID. Titles can be translated or repeated.
	digest := sha256.Sum256([]byte(b.ID))
	return fmt.Sprintf("wf_%x", digest[:12])
}

func workflowTool(role cfg.Role, name string) (cfg.WorkflowBinding, bool) {
	for _, b := range role.Workflows.Tools {
		if workflowAlias(b) == name {
			return b, true
		}
	}
	return cfg.WorkflowBinding{}, false
}

func argumentSchema(fields []wf.Field, bindings []cfg.WorkflowBinding) map[string]any {
	props := map[string]any{}
	required := []string{}
	for _, f := range fields {
		typ := map[string]string{"int": "integer", "float": "number", "bool": "boolean"}[f.Type]
		if typ == "" {
			typ = f.Type
		}
		property := map[string]any{"type": typ}
		if typ == "array" {
			property["items"] = map[string]any{}
		}
		var notes []string
		for _, b := range bindings {
			ref := b.Inputs[f.Name]
			if note := strings.TrimSpace(ref.Description); ref.Source == "argument" && note != "" && !slices.Contains(notes, note) {
				notes = append(notes, note)
			}
		}
		if len(notes) > 0 {
			property["description"] = strings.Join(notes, "\n")
		}
		props[f.Name] = property
		if f.Required && !f.HasDefault {
			required = append(required, f.Name)
		}
	}
	return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}

func (a *agentState) workflowTools(role cfg.Role) []llm.Tool {
	var tools []llm.Tool
	if a.Flows == nil {
		return nil
	}
	for _, b := range role.Workflows.Tools {
		spec := a.Flows.Specs[b.VersionID]
		schema, _ := json.Marshal(argumentSchema(cfg.WorkflowArguments(b, spec), []cfg.WorkflowBinding{b}))
		name := b.Name
		if name == "" {
			name = spec.Name
		}
		description := b.Description
		if description == "" {
			description = spec.Description
		}
		if b.ForwardDocuments && len(a.CurrentDocuments) > 0 {
			description += " 可阅读本轮文档。"
		}
		if b.ForwardImages && len(a.CurrentImages) > 0 {
			description += " 可查看本轮图片。"
		}
		tools = append(tools, llm.Tool{Name: workflowAlias(b), Description: strings.TrimSpace(name + " " + description), Schema: schema})
	}
	return tools
}

func workflowArguments(raw json.RawMessage) (map[string]any, error) {
	var args map[string]any
	if json.Unmarshal(raw, &args) != nil || args == nil {
		return nil, errAction
	}
	return args, nil
}

func (a *agentState) validateArguments(b cfg.WorkflowBinding, args map[string]any) error {
	if a.Flows == nil {
		return ErrCheckpoint
	}
	spec, ok := a.Flows.Specs[b.VersionID]
	if !ok || spec.AppID != b.AppID {
		return ErrCheckpoint
	}
	fields := cfg.WorkflowArguments(b, spec)
	for k := range args {
		if !slices.ContainsFunc(fields, func(f wf.Field) bool { return f.Name == k }) {
			return errAction
		}
	}
	return wf.ValidateInputs(wf.Spec{Inputs: fields}, args)
}

// task and current refer to the current invocation, never the chat history
// or a sibling's intermediate results. A false/zero value is present.
func (f *taskFlow) mapped(b cfg.WorkflowBinding, args map[string]any, spec wf.Spec) (string, map[string]any, error) {
	text := f.Current
	values := map[string]any{}
	for key, src := range b.Inputs {
		var v any
		present := true
		switch src.Source {
		case "task":
			v = f.Original
		case "current":
			v = f.Current
		case "constant":
			v = src.Value
		case "argument":
			v, present = args[key]
		case "step":
			result, ok := f.Results[src.StepID]
			present = ok
			if ok {
				if src.Field == "" {
					v = result.Result.Text
				} else {
					v, present = result.Result.Fields[src.Field]
				}
			}
		default:
			return "", nil, ErrCheckpoint
		}
		if !present {
			if key == "text" && src.Source != "argument" {
				return "", nil, errWorkflowInput
			}
			continue
		}
		if key == "text" {
			var ok bool
			if text, ok = v.(string); !ok || strings.ContainsRune(text, 0) {
				return "", nil, errWorkflowInput
			}
		} else {
			values[key] = v
		}
	}
	if wf.ValidateInputs(spec, values) != nil {
		return "", nil, errWorkflowInput
	}
	return text, values, nil
}
