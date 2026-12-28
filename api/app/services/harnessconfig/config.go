// Package harnessconfig manages private team drafts and immutable releases.
package harnessconfig

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/mcp"
	"github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/app/services/skills"
	"github.com/allotroper/floqex/api/app/services/toolruntime"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/base"
	"gorm.io/gorm"
)

var (
	ErrDenied           = errors.New("无权访问该智能体")
	ErrInvalid          = errors.New("智能体配置无效")
	ErrImageConfig      = invalid("图片输入配置有误")
	ErrUnconnected      = invalid("存在未连接的节点")
	errDetachedEnd      = fmt.Errorf("%w，请连接结束节点", ErrUnconnected)
	ErrConflict         = errors.New("草稿已更新，请重新加载后再操作")
	ErrModelUnavailable = errors.New("请选择当前工作空间内可用的语言模型")
	ErrMCPUnavailable   = invalid("MCP 工具不可用，请检查服务、工具启用状态和调用策略。若已更换服务地址或凭据，请重新绑定工具并发布智能体")
	ErrNotPublished     = errors.New("智能体尚未发布")
)

type Config struct {
	Workflows        WorkflowSet       `json:"workflows,omitzero"`
	PendingWorkflows []PendingWorkflow `json:"pending_workflows,omitzero"`
	EndDetached      *bool             `json:"end_detached,omitempty"`
	Revision         int64             `json:"revision"`
	Stream           bool              `json:"stream"`
	Async            bool              `json:"async,omitempty"`
	// Missing on older releases, which keep their original per-channel contract.
	IncludeSteps  *bool               `json:"include_steps,omitempty"`
	RootRole      Role                `json:"root_role"`
	Roles         []Role              `json:"roles"`
	Delegations   []Delegation        `json:"delegations"`
	Limits        Limits              `json:"limits"`
	FailurePolicy string              `json:"failure_policy"`
	Layout        map[string]Position `json:"layout"`
}

type Role struct {
	ReceiveFiles      *bool            `json:"receive_files,omitempty"`
	AllowFileHistory  bool             `json:"allow_file_history,omitempty"`
	ReceiveDocuments  bool             `json:"receive_documents,omitempty"`
	ReceiveImages     bool             `json:"receive_images,omitempty"`
	AllowImageHistory bool             `json:"allow_image_history,omitempty"`
	Workflows         WorkflowSet      `json:"workflows,omitzero"`
	ID                string           `json:"id"`
	PublicID          *string          `json:"node_id,omitempty"`
	Name              string           `json:"name"`
	Prompt            string           `json:"prompt"`
	ProviderID        string           `json:"provider_id"`
	ModelID           string           `json:"model_id"`
	ModelParams       ModelParams      `json:"model_params,omitzero"`
	TimeoutSeconds    int64            `json:"timeout_seconds,omitempty"`
	SkillBindings     []skills.Binding `json:"skill_bindings,omitempty"`
	AllowSkillDrafts  bool             `json:"allow_skill_drafts,omitempty"`
	MCPBindings       []mcp.Binding    `json:"mcp_bindings,omitempty"`
	Tools             []string         `json:"tools"` // Legacy wire field. New drafts cannot grant tools.
	Required          bool             `json:"required"`
	AllowTemporary    bool             `json:"allow_temporary,omitempty"`
	AppID             string           `json:"app_id,omitempty"`
	VersionID         string           `json:"version_id,omitempty"`
	FollowLatest      bool             `json:"follow_latest,omitempty"`
}

// Read older drafts, releases and checkpoints, but always emit node_id.
// Custom decoding must preserve the draft endpoint's strict field checks.
func (r *Role) UnmarshalJSON(raw []byte) error {
	type role Role
	var in struct {
		role
		LegacyID *string `json:"role_id"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil {
		return err
	}
	if in.LegacyID != nil {
		if in.PublicID != nil {
			return invalid("请仅提交节点 ID")
		}
		in.PublicID = in.LegacyID
	}
	*r = Role(in.role)
	return nil
}

// OutputID is the identifier in public step data. Delegation, workflow
// bindings and authorization always use the immutable graph ID.
func (r Role) OutputID() string {
	if r.PublicID != nil && *r.PublicID != "" {
		return *r.PublicID
	}
	return r.ID
}

// Keep omitted fields out of drafts and snapshots, including old roles whose
// sampling values come entirely from the selected provider model.
type ModelParams struct {
	Temperature    *float64 `json:"temperature,omitempty"`
	TopP           *float64 `json:"top_p,omitempty"`
	MaxTokens      *int     `json:"max_tokens,omitempty"`
	EnableThinking *bool    `json:"enable_thinking,omitempty"`
}

// Check the original values before narrowing them to the provider's float32s.
func (p ModelParams) ChatParams() (base.ChatParams, error) {
	var out base.ChatParams
	for _, v := range []*float64{p.Temperature, p.TopP} {
		if v != nil && (math.IsNaN(*v) || *v < 0 || *v > 1) {
			return out, invalid("温度和 Top P 必须在 0 到 1 之间")
		}
	}
	if p.MaxTokens != nil {
		if *p.MaxTokens < 1 || *p.MaxTokens > 128000 {
			return out, invalid("最大输出 Token 数必须是 1 到 128000 之间的整数")
		}
		out.MaxTokens = *p.MaxTokens
	}
	if p.Temperature != nil {
		out.Temperature = new(float32(*p.Temperature))
	}
	if p.TopP != nil {
		out.TopP = new(float32(*p.TopP))
	}
	if p.EnableThinking != nil {
		out.EnableThinking = *p.EnableThinking
	}
	return out, nil
}

// CheckSkillTools enforces requirements against the caller's own role. Only
// explicit role bindings can make a reviewed MCP tool available.
func (r Role) CheckSkillTools(items []skills.Resolved) error {
	for _, item := range items {
		for _, id := range item.RequiredToolIDs {
			if !slices.ContainsFunc(r.MCPBindings, func(b mcp.Binding) bool { return b.ToolID == id }) {
				return ErrSkillDependency
			}
		}
	}
	return nil
}

var ErrSkillDependency = invalid("技能所需的 MCP 工具未绑定到当前角色，请检查角色授权或移除该技能")

// ResolveMCPTools applies the same binding checks at validation and run creation.
func (r Role) ResolveMCPTools(db *gorm.DB, scope harness.Scope) ([]mcp.Resolved, error) {
	tools, err := toolruntime.Catalog(db, scope.WorkspaceID, scope.UserID, r.MCPBindings)
	if errors.Is(err, mcp.ErrDenied) || errors.Is(err, mcp.ErrInvalid) {
		return nil, ErrMCPUnavailable
	}
	return tools, err
}

func (r Role) hasLocalSettings() bool {
	return r.Workflows.hasBindings() || r.AllowSkillDrafts || len(r.SkillBindings) > 0 || len(r.MCPBindings) > 0 || r.AllowTemporary || r.Prompt != "" || r.ProviderID != "" || r.ModelID != "" || r.ModelParams != (ModelParams{}) || len(r.Tools) > 0
}

// RoundTimeout applies only while this role calls its model. Older snapshots
// and cleared inputs both use zero, leaving cancellation to the worker.
func (r Role) RoundTimeout() (time.Duration, error) {
	if r.TimeoutSeconds < 0 || r.TimeoutSeconds > math.MaxInt64/int64(time.Second) {
		return 0, invalid("单轮超时秒数超出有效范围")
	}
	return time.Duration(r.TimeoutSeconds) * time.Second, nil
}

type Limits struct {
	MaxSteps    int `json:"max_steps"`
	MaxDepth    int `json:"max_depth"`
	MaxChildren int `json:"max_children"`
}

type Delegation struct {
	From        string            `json:"from"`
	To          string            `json:"to"`
	Trigger     string            `json:"trigger,omitempty"`
	Description string            `json:"description,omitempty"`
	Workflows   []WorkflowBinding `json:"workflows,omitzero"`
}

func (e Delegation) key() [2]string { return [2]string{e.From, e.To} }

// Automatic preserves the execution rules of drafts, snapshots and running
// tasks saved before the editor supported an explicit trigger.
func (e Delegation) Automatic() bool {
	if e.Trigger == "" {
		return len(e.Workflows) > 0
	}
	return e.Trigger == "sequence"
}

// ValidateTrigger checks the same connection options on drafts and checkpoints.
func (e Delegation) ValidateTrigger() error {
	return validateTrigger(e.Trigger, e.Description)
}

func validateTrigger(trigger, description string) error {
	if trigger != "" && trigger != "sequence" && trigger != "on_demand" {
		return invalid("连线触发方式必须为依次执行或按需调用")
	}
	if utf8.RuneCountInString(description) > 4096 || strings.ContainsRune(description, 0) {
		return invalid("连线调用说明无效或超过 4096 个字符")
	}
	return nil
}

type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Role IDs cannot contain a colon. A workflow may be bound more than once,
// so its position belongs to the binding, not the workflow application.
const bindingLayoutPrefix = "binding:"

func (c *Config) bindingLayoutKeys() map[string]bool {
	keys := make(map[string]bool)
	for _, b := range c.WorkflowBindings() {
		keys[bindingLayoutPrefix+b.ID] = true
	}
	return keys
}

func validID(id string) bool {
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}

var roleID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")

func invalid(reason string) error { return fmt.Errorf("%w，%s", ErrInvalid, reason) }

// Accept old pinned drafts and releases, as well as identity-only bindings.
// Keep the legacy follow_latest wire shape for older clients. Copy before
// replacing entries so a rejected save never changes the caller's bindings.
func (c *Config) normalizeMCP() error {
	for i := -1; i < len(c.Roles); i++ {
		r := &c.RootRole
		if i >= 0 {
			r = &c.Roles[i]
		}
		if len(r.MCPBindings) > 16 {
			return invalid("每个角色最多绑定 16 个 MCP 工具")
		}
		r.MCPBindings = slices.Clone(r.MCPBindings)
		for j, b := range r.MCPBindings {
			if b.ToolVersionID != "" && (b.FollowLatest || !validID(b.ToolVersionID)) {
				return invalid("MCP 工具绑定无效")
			}
			r.MCPBindings[j] = b.Latest()
		}
	}
	return nil
}

// A blank model pair is valid in progress. Runtime copies materialize inherited
// references without changing the stored draft or resolving credentials.
func (c *Config) validate(db *gorm.DB, scope harness.Scope, phase workflowPhase, checkReferences bool) error {
	runnable := phase != workflowDraft
	if c.Stream && c.Async {
		return invalid("流式返回和异步提交不能同时开启")
	}
	l := c.Limits
	if c.Revision < 1 || l.MaxSteps < 1 || l.MaxSteps > 64 || l.MaxDepth < 1 || l.MaxDepth > 8 || l.MaxChildren < 1 || l.MaxChildren > 16 {
		return invalid("请检查草稿版本、步数、层级和子任务限制")
	}
	switch c.FailurePolicy {
	case "required", "best_effort", "fail_fast":
	default:
		return invalid("请选择失败处理策略")
	}
	if c.RootRole.ID != "root" || len(c.Roles) > 16 {
		return invalid("需要一个主角色，子角色最多 16 个")
	}
	if err := c.normalizeMCP(); err != nil {
		return err
	}
	if c.Roles == nil {
		c.Roles = []Role{}
	}
	if c.Delegations == nil {
		if len(c.Roles) != 0 {
			return invalid("请显式提交角色连线，暂无连线时使用空数组")
		}
		c.Delegations = []Delegation{}
	}
	if c.Layout == nil {
		c.Layout = map[string]Position{}
	}
	ids := c.roleIndex()
	if err := c.validateGraph(ids, phase); err != nil {
		return err
	}
	if err := c.validateLayout(ids); err != nil {
		return err
	}
	// Check the complete stored menu before a caller selects one action or
	// a referenced team drops its manual actions entirely.
	if runnable {
		if err := c.validateManualSources(); err != nil {
			return err
		}
	}
	checked := map[[2]string]bool{}
	for i := -1; i < len(c.Roles); i++ {
		r := &c.RootRole
		if i >= 0 {
			r = &c.Roles[i]
		}
		if _, err := r.RoundTimeout(); err != nil {
			return err
		}
		if _, err := r.ModelParams.ChatParams(); err != nil {
			return err
		}
		if len(r.Tools) != 0 {
			return invalid("不支持为角色配置内置工具，请重新加载草稿")
		}
		r.Tools = []string{}
		if r.AppID != "" {
			if i < 0 || r.hasLocalSettings() {
				return invalid("已发布智能体只能配置引用、名称、节点 ID、单轮超时和必需标记")
			}
			// Only a newly saved fixed reference may omit its version.
			lookup := *r
			if !runnable && !r.FollowLatest && r.VersionID == "" {
				lookup.FollowLatest = true
			}
			if !validReference(scope, lookup) {
				return invalid("智能体引用或版本无效")
			}
			if checkReferences {
				target, id, err := Resolve(db, scope, lookup)
				if err != nil {
					return err
				}
				if runnable {
					if err := r.ValidateVision(db, scope.WorkspaceID, target.RootRole.ProviderID, target.RootRole.ModelID); err != nil {
						return err
					}
				}
				if !r.FollowLatest {
					r.VersionID = id
				}
			}
			continue
		}
		if r.VersionID != "" || r.FollowLatest {
			return invalid("本地角色不能指定应用版本")
		}
		if len(r.SkillBindings) > 0 {
			items, err := skills.Inspect(db, scope.WorkspaceID, scope.UserID, r.SkillBindings, false)
			if err != nil {
				return invalid("技能未发布、已停用或版本不可用，请检查角色绑定")
			}
			if runnable {
				if err := r.CheckSkillTools(items); err != nil {
					return err
				}
			}
		}
		if _, err := r.ResolveMCPTools(db, scope); err != nil {
			return err
		}
		if r.ProviderID == "" && r.ModelID == "" {
			if !runnable {
				continue
			}
			r.ProviderID, r.ModelID = c.RootRole.ProviderID, c.RootRole.ModelID
		}
		if !validID(r.ProviderID) || !validID(r.ModelID) {
			return ErrModelUnavailable
		}
		if runnable {
			if err := r.ValidateVision(db, scope.WorkspaceID, r.ProviderID, r.ModelID); err != nil {
				return err
			}
		}
		key := [2]string{r.ProviderID, r.ModelID}
		if checked[key] {
			continue
		}
		var n int64
		err := db.Table("core_providers AS p").Joins("JOIN core_provider_models AS m ON m.provider_id=p.id").
			Where("p.workspace_id=? AND p.id=? AND p.is_available=? AND m.id=? AND m.is_available=? AND m.model_type=?", scope.WorkspaceID, r.ProviderID, true, r.ModelID, true, "llm").Count(&n).Error
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrModelUnavailable
		}
		checked[key] = true
	}
	return nil
}

func (r Role) ValidateVision(db *gorm.DB, workspace, providerID, modelID string) error {
	if !r.ReceiveImages && !r.AllowImageHistory {
		return nil
	}
	yes, err := provider.SupportsVision(db, workspace, providerID, modelID)
	if err != nil || !yes {
		return fmt.Errorf("%w，角色 %s（%s）的模型未开启图片输入", ErrImageConfig, r.Name, r.OutputID())
	}
	return nil
}

// The public capability excludes manual actions with their own input form.
func (c Config) AcceptsImages() bool {
	if c.RootRole.ReceiveImages {
		return true
	}
	for _, r := range c.Roles {
		if r.ReceiveImages {
			return true
		}
	}
	for _, b := range c.workflowBindings(false) {
		if b.ForwardImages {
			return true
		}
	}
	return false
}

func (r Role) ReceivesFiles() bool {
	if r.ReceiveFiles != nil {
		return *r.ReceiveFiles
	}
	return r.ReceiveDocuments
}

// AcceptsFiles excludes manual workflows, which have their own intake.
func (c Config) AcceptsFiles() bool {
	if c.RootRole.ReceivesFiles() {
		return true
	}
	for _, r := range c.Roles {
		if r.ReceivesFiles() {
			return true
		}
	}
	for _, b := range c.workflowBindings(false) {
		if b.ForwardsFiles() {
			return true
		}
	}
	return false
}

// AcceptsDocuments preserves the old capability projection for existing clients.
func (c Config) AcceptsDocuments() bool { return c.AcceptsFiles() }

func (c Config) roleIndex() map[string]Role {
	ids := map[string]Role{c.RootRole.ID: c.RootRole}
	for _, r := range c.Roles {
		ids[r.ID] = r
	}
	return ids
}

func (c Config) validateLayout(ids map[string]Role) error {
	var bindings map[string]bool
	for id, p := range c.Layout {
		if id != "terminal:start" && id != "terminal:end" && ids[id].ID == "" {
			if bindings == nil {
				bindings = c.bindingLayoutKeys()
			}
			if !bindings[id] {
				return invalid("布局包含未知节点")
			}
		}
		if math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) || math.IsNaN(p.X) || math.IsNaN(p.Y) {
			return invalid("布局包含无效坐标")
		}
	}
	return nil
}

func (c Config) validateNodeIDs(roles map[string]Role, phase workflowPhase) error {
	bindings := c.WorkflowBindings()
	// Older releases could reuse binding IDs across node types. They never
	// specified public workflow IDs. Enforce the full namespace on every
	// draft, debug run and publication, including those with default IDs.
	legacy := phase == workflowRun && !slices.ContainsFunc(bindings, func(b *WorkflowBinding) bool {
		return b.SourceBindingID == "" && b.PublicID != nil
	})
	seen := make(map[string]bool, len(roles))
	add := func(id string, root bool) error {
		if !roleID.MatchString(id) {
			return invalid("节点 ID 需为 1–64 个字符，仅支持英文字母、数字、下划线和短横线")
		}
		if id == "root" && !root || !legacy && (id == "start" || id == "end") {
			return invalid("root、start 和 end 分别保留给主智能体、开始和结束节点")
		}
		if seen[id] {
			return invalid(fmt.Sprintf("节点 ID %q 已被使用，角色和工作流的节点 ID 不能重复", id))
		}
		seen[id] = true
		return nil
	}
	for _, r := range roles {
		if err := add(r.OutputID(), r.ID == "root"); err != nil {
			return err
		}
	}
	if legacy {
		return nil
	}
	for _, b := range bindings {
		if b.SourceBindingID != "" {
			continue // A linked manual action shares its source node.
		}
		if err := add(b.OutputID(), false); err != nil {
			return err
		}
	}
	return nil
}

func (c Config) validateGraph(ids map[string]Role, phase workflowPhase) error {
	runnable := phase != workflowDraft
	if len(ids) != len(c.Roles)+1 {
		return invalid("角色标识需唯一")
	}
	for _, r := range ids {
		if !roleID.MatchString(r.ID) || strings.TrimSpace(r.Name) == "" || utf8.RuneCountInString(r.Name) > 128 || utf8.RuneCountInString(r.Prompt) > 16384 {
			return invalid("角色标识无效、名称为 1–128 字符，提示词最多 16384 字符")
		}
	}
	if err := c.validateNodeIDs(ids, phase); err != nil {
		return err
	}
	// Legacy drafts have an implicit connection to End. Only an explicit
	// detach suppresses it, and a complete delivery chain already reaches End.
	if c.EndDetached != nil && *c.EndDetached {
		if runnable {
			return errDetachedEnd
		}
		if len(c.Workflows.Post) != 0 || len(c.RootRole.Workflows.Post) != 0 {
			return invalid("已有交付工作流连接结束节点，请先断开该工作流")
		}
	}
	if err := c.validatePending(ids, runnable); err != nil {
		return err
	}
	edges := map[[2]string]bool{}
	out := map[string][]string{}
	degree := map[string]int{}
	for _, e := range c.Delegations {
		if ids[e.From].ID == "" || ids[e.To].ID == "" || ids[e.From].AppID != "" || e.From == e.To || e.To == "root" || edges[e.key()] {
			return invalid("委派关系包含未知角色、重复边或非法目标")
		}
		if err := e.ValidateTrigger(); err != nil {
			return err
		}
		edges[e.key()] = true
		out[e.From] = append(out[e.From], e.To)
		degree[e.To]++
		if len(out[e.From]) > c.Limits.MaxChildren {
			return invalid("同一角色的委派数量超限")
		}
	}
	queue := []string{"root"}
	// Each disconnected component has an extra source or a cycle. Traverse
	// all sources in drafts so depth and cycle checks cover the whole board.
	for _, r := range c.Roles {
		if degree[r.ID] == 0 {
			if runnable {
				return fmt.Errorf("%w，请将角色「%s」接入主角色所在的路径", ErrUnconnected, r.Name)
			}
			queue = append(queue, r.ID)
		}
	}
	depth := map[string]int{}
	for i := 0; i < len(queue); i++ {
		id := queue[i]
		for _, next := range out[id] {
			depth[next] = max(depth[next], depth[id]+1)
			if depth[next] > c.Limits.MaxDepth {
				return invalid("委派深度超限")
			}
			degree[next]--
			if degree[next] == 0 {
				queue = append(queue, next)
			}
		}
	}
	if len(queue) != len(ids) {
		return invalid("角色连线形成循环")
	}
	return nil
}
