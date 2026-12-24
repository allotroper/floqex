package harnessconfig

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	wf "github.com/allotroper/floqex/api/app/services/workflowruntime"
	"gorm.io/gorm"
)

type workflowPhase int

const (
	workflowDraft workflowPhase = iota
	workflowRelease
	workflowRun
)

type workflowValidator struct {
	db        *gorm.DB
	workspace string
	phase     workflowPhase
	specs     map[[2]string]wf.Spec
	ids       map[string]bool
}

// PinWorkflows operates on a single team's private run copy, before aliases
// are expanded. The scheduler has already removed unselected manual actions.
// All floating uses of one app resolve to the same immutable version.
func PinWorkflows(db *gorm.DB, workspaceID string, cfg *Config) error {
	if cfg == nil || !validID(workspaceID) {
		return ErrInvalid
	}
	if err := cfg.validateGraph(cfg.roleIndex(), workflowRun); err != nil {
		return err
	}
	copy := *cfg
	copy.cloneWorkflowBindings()
	if err := copy.validateWorkflows(db, workspaceID, workflowRun, nil); err != nil {
		return err
	}
	*cfg = copy
	return nil
}

func (c *Config) validateWorkflows(db *gorm.DB, workspace string, phase workflowPhase, previous map[string]Role) error {
	roles := map[string]*Role{c.RootRole.ID: &c.RootRole}
	for i := range c.Roles {
		roles[c.Roles[i].ID] = &c.Roles[i]
	}
	if err := c.normalizeWorkflowTools(roles, previous); err != nil {
		return err
	}

	v := workflowValidator{db: private(db), workspace: workspace, phase: phase, specs: make(map[[2]string]wf.Spec), ids: make(map[string]bool)}
	root := &c.RootRole.Workflows
	team := &c.Workflows
	// A root task and each child have separate namespaces for prior results.
	// Only fixed steps produce stable sources for a later mapping.
	prior := make(map[string]wf.Spec)
	if err := v.list(team.Pre, "pre", prior); err != nil {
		return err
	}
	if err := v.list(root.Pre, "pre", prior); err != nil {
		return err
	}
	if err := v.list(team.Manual, "manual", prior); err != nil {
		return err
	}
	if err := v.list(root.Tools, "tool", prior); err != nil {
		return err
	}
	if err := v.list(root.Post, "post", prior); err != nil {
		return err
	}
	if err := v.list(team.Post, "post", prior); err != nil {
		return err
	}
	// Root and team postprocessors act on the same candidate. If the root
	// approved a draft, a later rewrite must be reviewed again before delivery.
	if hasWorkflowMode(root.Post, "review") && !hasWorkflowMode(team.Post, "review") &&
		(hasWorkflowMode(team.Post, "append") || hasWorkflowMode(team.Post, "replace")) {
		return invalid("主角色审核后正文又有修改，请在最后一次修改后增加审核节点")
	}

	for i := range c.Roles {
		r := &c.Roles[i]
		if r.AppID != "" && r.Workflows.hasBindings() {
			return invalid("引用角色不能覆盖目标工作流")
		}
		local := make(map[string]wf.Spec)
		if err := v.list(r.Workflows.Pre, "pre", local); err != nil {
			return err
		}
		if err := v.list(r.Workflows.Tools, "tool", local); err != nil {
			return err
		}
		if err := v.list(r.Workflows.Post, "post", local); err != nil {
			return err
		}
	}
	// Automatic branches share their parent's final result. Each on-demand
	// branch gets a separate tool call and its own input schema.
	sharedTypes := make(map[[2]string]string)
	for _, edge := range c.Delegations {
		if len(edge.Workflows) == 0 {
			continue
		}
		steps := make(map[string]wf.Spec)
		if err := v.list(edge.Workflows, "handoff", steps); err != nil {
			return err
		}
		types := sharedTypes
		if !edge.Automatic() {
			types = make(map[[2]string]string)
		}
		for _, b := range edge.Workflows {
			for _, arg := range WorkflowArguments(b, steps[b.ID]) {
				key := [2]string{edge.From, arg.Name}
				if prev, ok := types[key]; ok && prev != arg.Type {
					return invalid(fmt.Sprintf("角色 %q 的输出参数 %q 类型冲突，工作流 %q 要求 %s，其他节点要求 %s", edge.From, arg.Name, b.Name, arg.Type, prev))
				}
				types[key] = arg.Type
			}
		}
	}
	// A shared tool must work in every selected role's task. Even a valid
	// reference to the root's pre-step would leak data to a delegated role.
	if err := v.list(team.Tools, "tool", nil); err != nil {
		return err
	}
	for _, chain := range c.PendingWorkflows {
		if err := v.list(chain.Workflows, "pending", nil); err != nil {
			return err
		}
	}
	// Compare resolved versions, before a shared node becomes several grants.
	if err := c.validateManualSources(); err != nil {
		return err
	}
	if phase == workflowRun {
		for _, b := range team.Tools {
			for _, id := range b.RoleIDs {
				r := roles[id]
				local := b
				local.RoleIDs = nil
				r.Workflows.Tools = append(r.Workflows.Tools, local)
			}
		}
		team.Tools = nil
	}
	return nil
}

// A linked menu entry uses the same workflow and version as its node, but
// keeps its own ID, input mapping and result mode. Never cross team boundaries.
func (c *Config) validateManualSources() error {
	if len(c.Workflows.Manual) == 0 {
		return nil
	}
	sources := map[string]*WorkflowBinding{}
	for _, b := range c.workflowBindings(false) {
		sources[b.ID] = b
	}
	for i := range c.Workflows.Manual {
		item := &c.Workflows.Manual[i]
		if item.SourceBindingID == "" {
			continue
		}
		b := sources[item.SourceBindingID]
		if b == nil || b.ID == item.ID {
			return invalid("手动调用关联的工作流节点不存在或已被其他手动调用使用")
		}
		if item.AppID != b.AppID || item.VersionID != b.VersionID || item.FollowLatest != b.FollowLatest {
			return invalid("手动调用与关联节点的工作流、版本及跟随策略必须一致")
		}
		item.PublicID = new(b.OutputID())
		delete(sources, b.ID)
	}
	return nil
}

func hasWorkflowMode(list []WorkflowBinding, mode string) bool {
	return slices.ContainsFunc(list, func(b WorkflowBinding) bool { return b.Mode == mode })
}

// Independent grants take precedence. Persist the removal from the shared
// list so deleting a local grant cannot silently reactivate an earlier one.
func (c *Config) normalizeWorkflowTools(roles map[string]*Role, previous map[string]Role) error {
	if len(c.Workflows.Manual) > 64 || len(c.Workflows.Tools) > 64 {
		return invalid("手动工作流和共享工作流分别最多绑定 64 个")
	}
	local := make(map[[2]string]bool)
	count := make(map[string]int)
	for id, role := range roles {
		if len(role.Workflows.Manual) > 0 {
			return invalid("手动工作流只能在智能体上配置")
		}
		if len(role.Workflows.Tools) > 16 {
			return invalid("每个角色最多可按需调用 16 个工作流")
		}
		for _, b := range role.Workflows.Tools {
			key := [2]string{id, b.AppID}
			if len(b.RoleIDs) != 0 || local[key] {
				return invalid("同一角色对同一工作流只能有一个独立工具绑定")
			}
			local[key] = true
			count[id]++
		}
	}
	shared := make(map[[2]string]bool)
	kept := c.Workflows.Tools[:0]
	for _, b := range c.Workflows.Tools {
		if len(b.RoleIDs) == 0 || len(b.RoleIDs) > 17 {
			return invalid("请为共享工具选择本地角色")
		}
		members := make([]string, 0, len(b.RoleIDs))
		for _, id := range b.RoleIDs {
			role := roles[id]
			if role == nil || role.AppID != "" {
				// Removing a role or replacing it with a reference also revokes its grants.
				if old, ok := previous[id]; ok && old.AppID == "" {
					continue
				}
				return invalid("共享工作流包含不存在的角色或引用角色")
			}
			key := [2]string{id, b.AppID}
			if shared[key] {
				return invalid("同一角色不能重复共享相同工作流")
			}
			shared[key] = true
			if local[key] {
				continue
			}
			count[id]++
			if count[id] > 16 {
				return invalid("每个角色最多可按需调用 16 个工作流")
			}
			members = append(members, id)
		}
		if len(members) > 0 {
			b.RoleIDs = members
			kept = append(kept, b)
		}
	}
	removed := len(kept) < len(c.Workflows.Tools)
	c.Workflows.Tools = kept
	if removed && len(c.Layout) != 0 {
		// Revoking the last shared grant also removes its card. A binding
		// reused by an independent tool keeps its position.
		keys := c.bindingLayoutKeys()
		c.Layout = maps.Clone(c.Layout)
		maps.DeleteFunc(c.Layout, func(key string, _ Position) bool {
			return strings.HasPrefix(key, bindingLayoutPrefix) && !keys[key]
		})
	}
	return nil
}

func (v *workflowValidator) list(list []WorkflowBinding, kind string, prior map[string]wf.Spec) error {
	if len(list) > 64 {
		return invalid("同一阶段工作流数量超限")
	}
	audited, changed := false, false
	for i := range list {
		b := &list[i]
		if !roleID.MatchString(b.ID) || len(b.ID) > 60 || v.ids[b.ID] {
			return invalid("工作流绑定标识需唯一，且为 1–60 位字母、数字、下划线或短横线")
		}
		v.ids[b.ID] = true
		spec, err := v.resolve(b)
		if err != nil {
			return err
		}
		if err := validateWorkflowBinding(*b, kind, spec, prior); err != nil {
			return err
		}
		if kind == "pre" || kind == "post" || kind == "handoff" {
			prior[b.ID] = spec
		}
		if kind == "post" {
			switch b.Mode {
			case "review":
				audited, changed = true, false
			case "replace", "append":
				changed = true
			}
		}
	}
	if audited && changed {
		return invalid("审核后修改了正文，请在本阶段最后一次替换或追加后再审核")
	}
	return nil
}

func (v *workflowValidator) resolve(b *WorkflowBinding) (wf.Spec, error) {
	if !validID(b.AppID) || (b.FollowLatest && b.VersionID != "") ||
		(!b.FollowLatest && !validID(b.VersionID) && !(v.phase == workflowDraft && b.VersionID == "")) {
		return wf.Spec{}, invalid("工作流引用或版本无效")
	}
	if utf8.RuneCountInString(b.Name) > 128 || utf8.RuneCountInString(b.Description) > 4096 ||
		strings.ContainsRune(b.Name+b.Description, 0) {
		return wf.Spec{}, invalid("工作流名称或说明无效")
	}
	key := [2]string{b.AppID, b.VersionID}
	spec, ok := v.specs[key]
	if !ok {
		var err error
		spec, err = wf.Inspect(v.db, v.workspace, b.AppID, b.VersionID)
		if errors.Is(err, wf.ErrConfiguration) {
			return wf.Spec{}, invalid(fmt.Sprintf("工作流 %q 未发布、已停用或版本不可用，请检查绑定", b.ID))
		}
		if err != nil {
			return wf.Spec{}, err
		}
		v.specs[key] = spec
	}
	if b.ForwardImages && v.phase != workflowDraft {
		if !spec.AcceptsImages || wf.CheckVision(v.db, v.workspace, b.AppID, spec.VersionID) != nil {
			return wf.Spec{}, fmt.Errorf("%w，工作流 %q 不能接收图片，请检查节点来源和模型能力", ErrImageConfig, b.ID)
		}
	}
	if b.ForwardDocuments && v.phase != workflowDraft && !spec.AcceptsDocuments {
		return wf.Spec{}, invalid(fmt.Sprintf("工作流 %q 不能接收文档，请检查模型节点的文档输入设置", b.ID))
	}
	if !b.FollowLatest || v.phase == workflowRun {
		b.VersionID = spec.VersionID
	}
	if strings.TrimSpace(b.Name) == "" {
		b.Name = spec.Name
	}
	return spec, nil
}

func validateWorkflowBinding(b WorkflowBinding, kind string, spec wf.Spec, prior map[string]wf.Spec) error {
	bad := func(msg string) error { return invalid(fmt.Sprintf("工作流 %q %s", b.Name, msg)) }
	if kind != "tool" && len(b.RoleIDs) > 0 || kind != "manual" && (b.SourceBindingID != "" || b.ReuseFrom != "" || b.AllowSwitch) {
		return bad("包含不适用于该阶段的配置")
	}
	switch kind {
	case "pre", "handoff":
		if !slices.Contains([]string{"context", "replace", "reference", "validate"}, b.Mode) {
			return bad("任务处理方式无效")
		}
	case "post":
		if !slices.Contains([]string{"replace", "append", "review", "keep"}, b.Mode) {
			return bad("结果处理方式无效")
		}
	case "pending":
		if !slices.Contains([]string{"", "context", "replace", "reference", "validate", "append", "review", "keep"}, b.Mode) {
			return bad("未连接的工作流不能配置为工具或手动菜单")
		}
	case "manual":
		if b.Mode != "direct" && b.Mode != "agent" {
			return bad("手动返回方式无效")
		}
		if b.Mode == "direct" && !b.AllowSwitch && b.Optional {
			return bad("只允许直接返回的手动工作流不能设为可选")
		}
		if b.ReuseFrom != "" {
			prev, ok := prior[b.ReuseFrom]
			if !ok || prev.AppID != spec.AppID || prev.VersionID != spec.VersionID {
				return bad("仅可复用上游节点中同一工作流、同一版本的结果")
			}
		}
	case "tool":
		if b.Mode != "" && b.Mode != "tool" {
			return bad("工具调用方式无效")
		}
	}
	if b.Mode == "review" || b.Mode == "validate" {
		if b.Optional || (b.PassedField == "" && kind != "pending") || (b.PassedField != "" && fieldType(spec.Outputs, b.PassedField) != "bool") ||
			(b.ReasonField != "" && fieldType(spec.Outputs, b.ReasonField) != "string") {
			return bad("校验或审核必须为必需，且通过字段为布尔值、可选原因字段为文本")
		}
		if arg, ok := b.Inputs["text"]; ok && arg.Source != "current" {
			return bad("校验或审核必须接收当前正文")
		}
	} else if b.PassedField != "" || b.ReasonField != "" {
		return bad("只有校验和审核可设置通过和原因字段")
	}
	for _, field := range spec.Inputs {
		if _, ok := b.Inputs[field.Name]; !ok && kind != "pending" && field.Required && !field.HasDefault {
			return bad(fmt.Sprintf("缺少必填参数 %q 的映射", field.Name))
		}
	}
	for name, ref := range b.Inputs {
		if (ref.Required || ref.Description != "") && ((kind != "tool" && kind != "handoff" && kind != "pending") || ref.Source != "argument") {
			return bad(fmt.Sprintf("参数 %q 需由智能体提供，才能设置必填或说明", name))
		}
		if utf8.RuneCountInString(ref.Description) > 512 || strings.ContainsRune(ref.Description, 0) {
			return bad(fmt.Sprintf("参数 %q 的说明无效或超过 512 个字符", name))
		}
		t := fieldType(spec.Inputs, name)
		if name == "text" {
			t = "string"
		}
		if t == "" || name == "conversation_id" || !validMapping(name, t, ref, kind, prior) {
			return bad(fmt.Sprintf("参数 %q 的来源无效、引用顺序错误或类型不匹配", name))
		}
	}
	return nil
}

func fieldType(fields []wf.Field, name string) string {
	for _, f := range fields {
		if f.Name == name {
			return f.Type
		}
	}
	return ""
}

func validMapping(name, t string, ref WorkflowInput, kind string, prior map[string]wf.Spec) bool {
	if ref.Source != "step" && (ref.StepID != "" || ref.Field != "") || ref.Source != "constant" && ref.Value != nil {
		return false
	}
	switch ref.Source {
	case "task", "current":
		return t == "string"
	case "step":
		// A disconnected card may have lost its predecessor temporarily.
		// Resolve ordering, scope and output types once both ends are set.
		if kind == "pending" {
			return roleID.MatchString(ref.StepID) && len(ref.StepID) <= 60 && !strings.ContainsRune(ref.Field, 0)
		}
		s, ok := prior[ref.StepID]
		if !ok {
			return false
		}
		from := "string"
		if ref.Field != "" {
			from = fieldType(s.Outputs, ref.Field)
		}
		return from == t || from == "int" && t == "float"
	case "constant":
		f := wf.Field{Name: name, Type: t, Required: true}
		return ref.Value != nil && wf.ValidateInputs(wf.Spec{Inputs: []wf.Field{f}}, map[string]any{name: ref.Value}) == nil
	case "argument":
		return kind == "tool" || kind == "manual" || kind == "handoff" || kind == "pending"
	}
	return false
}

// WorkflowArguments is the complete public schema. Mapped, constant and
// server-injected fields must never be advertised to a caller.
func WorkflowArguments(b WorkflowBinding, spec wf.Spec) []wf.Field {
	args := []wf.Field{}
	if b.Inputs["text"].Source == "argument" {
		args = append(args, wf.Field{Name: "text", Type: "string", Required: true})
	}
	for _, f := range spec.Inputs {
		if ref := b.Inputs[f.Name]; ref.Source == "argument" {
			// Require an explicit value for this call even when the workflow
			// has a private default. Never change another role's spec.
			if ref.Required {
				f.Required, f.HasDefault = true, false
			}
			args = append(args, f)
		}
	}
	return args
}

// HandoffArguments projects the fields an upstream role must produce for
// its pinned outgoing chains. A default belongs to one receiving workflow
// only. It cannot waive an explicit requirement from a different receiver.
func HandoffArguments(list []WorkflowBinding, specs map[string]wf.Spec) []wf.Field {
	var args []wf.Field
	indices := make(map[string]int)
	for _, b := range list {
		for _, field := range WorkflowArguments(b, specs[b.VersionID]) {
			if i, found := indices[field.Name]; found {
				if field.Required && !field.HasDefault {
					args[i].Required, args[i].HasDefault = true, false
				}
				continue
			}
			indices[field.Name] = len(args)
			args = append(args, field)
		}
	}
	return args
}
