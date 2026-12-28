package harnessconfig

import (
	"fmt"
	"slices"
	"strings"
)

// PendingWorkflow is a draft-only sequence with at least one open end.
// Fully connected sequences use the existing execution and delegation lists.
type PendingWorkflow struct {
	From        string            `json:"from,omitempty"`
	To          string            `json:"to,omitempty"`
	Trigger     string            `json:"trigger,omitempty"`
	Description string            `json:"description,omitempty"`
	Workflows   []WorkflowBinding `json:"workflows"`
}

// An editor that drops an explicit trigger might turn an on-demand chain
// into an automatic one. Track the first card too, because splitting a
// delegation and reconnecting it moves that card through PendingWorkflows.
func (c Config) checkConnectionEdit(previous Config) error {
	if c.PendingWorkflows == nil && len(previous.PendingWorkflows) != 0 {
		return invalid("请刷新页面后再编辑未连接的工作流")
	}
	if c.EndDetached == nil && previous.EndDetached != nil && *previous.EndDetached {
		return invalid("请刷新页面后再编辑结束节点的连线")
	}
	// An explicit deletion closes the menu entry. Retaining its ID without
	// the link would silently turn it into a standalone manual workflow.
	links := map[string]string{}
	for _, item := range previous.Workflows.Manual {
		links[item.ID] = item.SourceBindingID
	}
	for _, item := range c.Workflows.Manual {
		if source := links[item.ID]; source != "" && item.SourceBindingID != source {
			return invalid("请刷新页面后重新配置工作流节点的手动调用")
		}
	}
	edges := map[[2]string]Delegation{}
	explicit := map[string]bool{}
	for _, edge := range previous.Delegations {
		edges[edge.key()] = edge
		if edge.Trigger != "" && len(edge.Workflows) > 0 {
			explicit[edge.Workflows[0].ID] = true
		}
	}
	for _, chain := range previous.PendingWorkflows {
		if chain.Trigger != "" && len(chain.Workflows) > 0 {
			explicit[chain.Workflows[0].ID] = true
		}
	}
	for _, edge := range c.Delegations {
		old := edges[edge.key()]
		if edge.Trigger == "" && (old.Trigger != "" || len(edge.Workflows) > 0 && explicit[edge.Workflows[0].ID]) {
			return invalid("请刷新页面后重新选择连线的触发方式")
		}
		if edge.Workflows == nil && len(old.Workflows) > 0 {
			return invalid("请刷新页面后重新配置角色连线上的工作流")
		}
	}
	for _, chain := range c.PendingWorkflows {
		if chain.Trigger == "" && len(chain.Workflows) > 0 && explicit[chain.Workflows[0].ID] {
			return invalid("请刷新页面后重新选择未连接工作流的触发方式")
		}
	}
	return nil
}

func (c Config) validatePending(roles map[string]Role, runnable bool) error {
	total := 0
	for _, chain := range c.PendingWorkflows {
		total += len(chain.Workflows)
		if len(chain.Workflows) == 0 || len(chain.Workflows) > 64 || total > 256 {
			return invalid("每段未连接流程需要 1–64 个工作流，合计最多 256 个")
		}
		if chain.From != "" && chain.To != "" {
			return invalid("已连接两端的工作流必须写入执行顺序")
		}
		if err := validateTrigger(chain.Trigger, chain.Description); err != nil {
			return err
		}
		if chain.Trigger == "on_demand" && (chain.From == "start" || chain.To == "end") {
			return invalid("开始和结束节点的连线只能依次执行")
		}
		if chain.From != "" && chain.From != "start" {
			id, ok := strings.CutPrefix(chain.From, "role:")
			if !ok || roles[id].ID == "" || roles[id].AppID != "" {
				return invalid("未连接工作流的上游必须是开始节点或本地角色")
			}
		}
		if chain.To != "" && chain.To != "end" {
			id, ok := strings.CutPrefix(chain.To, "role:")
			if !ok || roles[id].ID == "" {
				return invalid("未连接工作流的下游必须是结束节点或已有角色")
			}
		}
		if runnable {
			node := chain.Workflows[0]
			missing := "上游和下游"
			if chain.From != "" {
				node = chain.Workflows[len(chain.Workflows)-1]
				missing = "下游"
			} else if chain.To != "" {
				missing = "上游"
			}
			return fmt.Errorf("%w，请连接工作流「%s」的%s", ErrUnconnected, node.Name, missing)
		}
	}
	return nil
}

// WorkflowSet separates execution stages from grants. Only the team owns a
// manual menu and shared tool grants. Roles keep their own local bindings.
type WorkflowSet struct {
	Pre    []WorkflowBinding `json:"pre,omitzero"`
	Post   []WorkflowBinding `json:"post,omitzero"`
	Tools  []WorkflowBinding `json:"tools,omitzero"`
	Manual []WorkflowBinding `json:"manual,omitzero"`
}

func (s WorkflowSet) IsZero() bool {
	return s.Pre == nil && s.Post == nil && s.Tools == nil && s.Manual == nil
}

func (s WorkflowSet) hasBindings() bool {
	return len(s.Pre)+len(s.Post)+len(s.Tools)+len(s.Manual) > 0
}

// Explicit [] clears a stage. Reject old clients that omit nonempty stages.
func (s WorkflowSet) omitted(previous WorkflowSet) bool {
	return s.Pre == nil && len(previous.Pre) > 0 ||
		s.Post == nil && len(previous.Post) > 0 ||
		s.Tools == nil && len(previous.Tools) > 0 ||
		s.Manual == nil && len(previous.Manual) > 0
}

// Never change the caller's binding versions or role lists on failed saves.
func (s WorkflowSet) clone() WorkflowSet {
	return WorkflowSet{
		Pre: slices.Clone(s.Pre), Post: slices.Clone(s.Post),
		Tools: slices.Clone(s.Tools), Manual: slices.Clone(s.Manual),
	}
}

func (c *Config) cloneWorkflowBindings() {
	c.Workflows = c.Workflows.clone()
	c.RootRole.Workflows = c.RootRole.Workflows.clone()
	c.Roles = slices.Clone(c.Roles)
	for i := range c.Roles {
		c.Roles[i].Workflows = c.Roles[i].Workflows.clone()
	}
	c.Delegations = slices.Clone(c.Delegations)
	for i := range c.Delegations {
		c.Delegations[i].Workflows = slices.Clone(c.Delegations[i].Workflows)
	}
	c.PendingWorkflows = slices.Clone(c.PendingWorkflows)
	for i := range c.PendingWorkflows {
		c.PendingWorkflows[i].Workflows = slices.Clone(c.PendingWorkflows[i].Workflows)
	}
}

// WorkflowBindings visits all bindings in a single team, including those
// between roles. Returned pointers refer to the supplied config so that the
// scheduler can pin versions on its private copy.
func (c *Config) WorkflowBindings() []*WorkflowBinding {
	return c.workflowBindings(true)
}

func (c *Config) workflowBindings(includeManual bool) []*WorkflowBinding {
	var result []*WorkflowBinding
	add := func(list []WorkflowBinding) {
		for i := range list {
			result = append(result, &list[i])
		}
	}
	addSet := func(set WorkflowSet) {
		add(set.Pre)
		add(set.Post)
		add(set.Tools)
		if includeManual {
			add(set.Manual)
		}
	}
	addSet(c.Workflows)
	addSet(c.RootRole.Workflows)
	for _, role := range c.Roles {
		addSet(role.Workflows)
	}
	for _, edge := range c.Delegations {
		add(edge.Workflows)
	}
	for _, chain := range c.PendingWorkflows {
		add(chain.Workflows)
	}
	return result
}

type WorkflowBinding struct {
	ForwardImages    bool                     `json:"forward_images,omitempty"`
	ForwardFiles     *bool                    `json:"forward_files,omitempty"`
	ForwardDocuments bool                     `json:"forward_documents,omitempty"`
	ID               string                   `json:"id"`
	PublicID         *string                  `json:"node_id,omitempty"`
	AppID            string                   `json:"app_id"`
	VersionID        string                   `json:"version_id,omitempty"`
	Name             string                   `json:"name,omitempty"`
	Description      string                   `json:"description,omitempty"`
	Mode             string                   `json:"mode,omitempty"`
	SourceBindingID  string                   `json:"source_binding_id,omitempty"`
	ReuseFrom        string                   `json:"reuse_from,omitempty"`
	PassedField      string                   `json:"passed_field,omitempty"`
	ReasonField      string                   `json:"reason_field,omitempty"`
	RoleIDs          []string                 `json:"role_ids,omitempty"`
	FollowLatest     bool                     `json:"follow_latest,omitempty"`
	Optional         bool                     `json:"optional,omitempty"`
	AllowSwitch      bool                     `json:"allow_switch,omitempty"`
	Inputs           map[string]WorkflowInput `json:"inputs,omitempty"`
}

func (b WorkflowBinding) ForwardsFiles() bool {
	if b.ForwardFiles != nil {
		return *b.ForwardFiles
	}
	return b.ForwardDocuments
}

// A binding's node ID can change without touching its layout, input mappings
// or grants. Linked manual entries use the ID of their source card.
func (b WorkflowBinding) OutputID() string {
	if b.PublicID != nil && *b.PublicID != "" {
		return *b.PublicID
	}
	if b.SourceBindingID != "" {
		return b.SourceBindingID
	}
	return b.ID
}

type WorkflowInput struct {
	Source string `json:"source"`
	StepID string `json:"step_id,omitempty"`
	Field  string `json:"field,omitempty"`
	Value  any    `json:"value,omitempty"`
	// Tool calls and structured role outputs may strengthen this contract.
	Required    bool   `json:"required,omitempty"`
	Description string `json:"description,omitempty"`
}

// WorkflowChoice contains only fields a Plaza caller may submit.
type WorkflowChoice struct {
	BindingID string         `json:"binding_id"`
	Mode      string         `json:"mode,omitempty"`
	Inputs    map[string]any `json:"inputs,omitempty"`
}
