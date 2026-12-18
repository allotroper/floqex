package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	model "github.com/allotroper/floqex/api/app/models/harness"
	ledger "github.com/allotroper/floqex/api/app/models/toolruntime"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/app/services/mcp"
	"github.com/allotroper/floqex/api/app/services/toolruntime"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	turnStep = "agent.turn"
	maxState = 4 << 20
)

var (
	errBudget = errors.New("harness: agent budget exhausted")
	errAction = errors.New("harness: invalid model action")
	errModel  = errors.New("harness: model round failed")
)

type Generator func(context.Context, *gorm.DB, llm.Request) (llm.Turn, error)

// StreamGenerator separates provider-visible thinking from answer text. Only
// the returned Turn is eligible for model history, receipts and delegation.
type StreamGenerator func(ctx context.Context, db *gorm.DB, req llm.Request, onText, onThinking func(string) error) (llm.Turn, error)

// NewAgentService exposes no free-form task execution. Only the trusted worker
// can generate a model turn. An HTTP submission cannot install a tool registry.
func NewAgentService(db *gorm.DB, generate Generator) (*Service, error) {
	if generate == nil {
		return NewStreamingAgentService(db, nil)
	}
	return NewStreamingAgentService(db, func(ctx context.Context, tx *gorm.DB, req llm.Request, _, _ func(string) error) (llm.Turn, error) {
		return generate(ctx, tx, req)
	})
}

func NewStreamingAgentService(db *gorm.DB, generate StreamGenerator) (*Service, error) {
	if db == nil {
		return nil, ErrInvalid
	}
	s := &Service{db: db.Session(&gorm.Session{Logger: logger.Discard})}
	if generate == nil {
		generate = llm.GenerateStreamWithThinking
	}
	s.generate = generate
	return s, nil
}

// Each invocation gets a distinct task, even when the same role is delegated
// multiple times. Slots preserve tool call order independent of completion order.
type agentTask struct {
	RoleID, Parent, Query string
	Depth, Slot           int
	History               []llm.Turn
	Failures              int
	Done                  bool
}
type agentState struct {
	Personal    []model.SkillGrant `json:",omitempty"`
	SkillNames  map[string]string  `json:",omitempty"`
	pending     []model.Step
	invocations []ledger.Invocation
	References  map[string]applicationRef
	Schema      int
	Config      cfg.Config
	FirstStep   string
	Steps       int
	Tasks       map[string]*agentTask
	Missing     []string
}
type stepInput struct {
	LoadedSkills []string `json:"loaded_skills,omitempty"`
	SkillName    string   `json:"skill_name,omitempty"`
	DraftID      string   `json:"draft_id,omitempty"`
	Task         string   `json:"task"`
	Slot         int      `json:"slot,omitempty"` // Older turn inputs include slot=-1.
}

func newState(config cfg.Config, query, history string) *agentState {
	if history != "" {
		query = "以下是本会话的历史记录，仅作背景。\n" + history + "\n本次用户问题\n" + query
	}
	return &agentState{Schema: 1, Config: config, Tasks: map[string]*agentTask{"root": {RoleID: "root", Query: query}}}
}

func (a *agentState) encode() (string, error) {
	b, err := json.Marshal(a)
	if err != nil {
		return "", ErrCheckpoint
	}
	if len(b) > maxState {
		return "", errBudget
	}
	return string(b), nil
}
func loadState(db *gorm.DB, id string) (model.AgentSession, *agentState, error) {
	var session model.AgentSession
	if err := db.Where("run_id=?", id).Take(&session).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return session, nil, ErrCheckpoint
		}
		return session, nil, err
	}
	var a agentState
	if len(session.State) > maxState || json.Unmarshal([]byte(session.State), &a) != nil || a.Schema != 1 || a.Tasks["root"] == nil || a.Steps < 1 || a.Steps > 64 {
		return session, nil, ErrCheckpoint
	}
	return session, &a, nil
}

func (a *agentState) role(id string) (cfg.Role, bool) {
	if id == "root" {
		return a.Config.RootRole, true
	}
	for _, role := range a.Config.Roles {
		if role.ID == id {
			return role, true
		}
	}
	return cfg.Role{}, false
}
func (a *agentState) scheduleTurn(runID, id, assignment string) error {
	if a.Steps >= a.Config.Limits.MaxSteps || a.Steps >= 64 {
		return errBudget
	}
	input := stepInput{Task: id}
	if t := a.Tasks[id]; t != nil && len(t.History) == 0 {
		role, _ := a.role(t.RoleID)
		for _, binding := range role.SkillBindings {
			if binding.Mode == "always" {
				input.LoadedSkills = append(input.LoadedSkills, a.SkillNames[binding.VersionID])
			}
		}
		if id == "root" {
			for _, g := range a.Personal {
				input.LoadedSkills = append(input.LoadedSkills, a.SkillNames[g.VersionID])
			}
		}
	}
	b, _ := json.Marshal(input)
	step := model.Step{ID: snowflake.GetStringID(), RunID: runID, Position: a.Steps, Kind: turnStep, Effect: ReadOnly, Input: string(b), Status: Queued, Assignment: assignment}
	if a.Steps == 0 {
		a.FirstStep = step.ID
	}
	a.Steps++
	a.pending = append(a.pending, step)
	return nil
}

// Queue a whole batch only after checking the new checkpoint fits. A budget
// failure must leave neither unaddressable children nor their wakeups behind.
func (a *agentState) flush(tx *gorm.DB) error {
	if len(a.pending) == 0 {
		return nil
	}
	if err := tx.Create(&a.pending).Error; err != nil {
		return err
	}
	if len(a.invocations) > 0 {
		if err := tx.Create(&a.invocations).Error; err != nil {
			return err
		}
	}
	for _, step := range a.pending {
		if step.Status == WaitingApproval {
			continue
		}
		if err := enqueue(tx, step); err != nil {
			return err
		}
	}
	return nil
}

func (a *agentState) tools(t *agentTask, role cfg.Role, catalog []mcp.Resolved) []llm.Tool {
	var tools []llm.Tool
	var allowed, names []string
	if t.Depth < a.Config.Limits.MaxDepth && len(a.Tasks)-1 < a.Config.Limits.MaxChildren {
		if role.AllowTemporary {
			tools = append(tools, llm.Tool{Name: "create_assistant", Description: "创建仅用于本次任务的临时助手。继承当前模型，无工具、委派或文件访问权。", Schema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"},"prompt":{"type":"string"},"task":{"type":"string"}},"required":["name","prompt","task"],"additionalProperties":false}`)})
		}
		for _, edge := range a.Config.Delegations {
			if edge.From == role.ID {
				if target, ok := a.role(edge.To); ok {
					allowed = append(allowed, target.ID)
					names = append(names, target.ID+" ("+target.Name+")")
				}
			}
		}
	}
	if len(allowed) > 0 {
		ids, _ := json.Marshal(allowed)
		tools = append(tools, llm.Tool{Name: "delegate", Description: "将独立任务交给指定角色。可并行调用。只传递 task 文本。可选角色 " + strings.Join(names, "、"), Schema: json.RawMessage(fmt.Sprintf(`{"type":"object","properties":{"role_id":{"type":"string","enum":%s},"task":{"type":"string"}},"required":["role_id","task"],"additionalProperties":false}`, ids))})
	}
	for _, item := range catalog {
		tools = append(tools, llm.Tool{Name: toolruntime.Alias(item.Binding), Description: item.ConnectionName + " / " + item.Name + " " + item.Description, Schema: item.InputSchema})
	}
	return tools
}

type delegation struct {
	RoleID string `json:"role_id"`
	Task   string `json:"task"`
}

func (a *agentState) validateCalls(id string, role cfg.Role, turn llm.Turn) error {
	t := a.Tasks[id]
	if len(turn.Calls) == 0 && strings.TrimSpace(turn.Text) == "" || len(turn.Calls) > 16 || len(turn.Results) > 0 || strings.ContainsRune(turn.Text, 0) {
		return errAction
	}
	seen := map[string]bool{}
	children := len(a.Tasks) - 1
	for _, c := range turn.Calls {
		if !validKey(c.ID) || seen[c.ID] || !json.Valid(c.Arguments) || len(c.Arguments) > 32<<10 {
			return errAction
		}
		seen[c.ID] = true
		switch c.Name {
		case loadSkill, readSkill, runScript, createDraft:
			if !a.allowedSkillCall(role, c) {
				return errAction
			}
		case "create_assistant":
			var temp temporary
			if !role.AllowTemporary || decode(c.Arguments, &temp) != nil || strings.TrimSpace(temp.Name) == "" || strings.TrimSpace(temp.Task) == "" || strings.ContainsRune(temp.Task, 0) || strings.TrimSpace(temp.Prompt) == "" || len(temp.Name) > 128 || len(temp.Task) > 16384 || len(temp.Prompt) > 8192 {
				return errAction
			}
			children++
			if children > a.Config.Limits.MaxChildren || t.Depth >= a.Config.Limits.MaxDepth {
				return errBudget
			}
		case "delegate":
			var d delegation
			if decode(c.Arguments, &d) != nil || strings.TrimSpace(d.Task) == "" || strings.ContainsRune(d.Task, 0) || len(d.Task) > 16<<10 || !slices.Contains(a.Config.Delegations, cfg.Delegation{From: role.ID, To: d.RoleID}) {
				return errAction
			}
			if _, ok := a.role(d.RoleID); !ok {
				return errAction
			}
			for cur := id; cur != ""; {
				ancestor := a.Tasks[cur]
				if ancestor == nil || ancestor.RoleID == d.RoleID {
					return errAction
				}
				cur = ancestor.Parent
			}
			children++
			if children > a.Config.Limits.MaxChildren || t.Depth >= a.Config.Limits.MaxDepth {
				return errBudget
			}
		default:
			if !slices.ContainsFunc(role.MCPBindings, func(b mcp.Binding) bool { return !b.FollowLatest && toolruntime.Alias(b) == c.Name }) {
				return errAction
			}
		}
	}
	// Reserve one continuation for the caller when dispatching a batch.
	if len(turn.Calls) > 0 && a.Steps+len(turn.Calls)+1 > a.Config.Limits.MaxSteps {
		return errBudget
	}
	return nil
}

func (s *Service) executeAgent(ctx context.Context, l *lease) (string, json.RawMessage, error) {
	db := s.db.WithContext(ctx)
	if l.step.Effect != ReadOnly {
		return Failed, nil, ErrInvalid
	}
	if l.step.Kind != turnStep {
		return Failed, nil, errAction
	}
	_, a, err := loadState(db, l.run.ID)
	if err != nil {
		if errors.Is(err, ErrCheckpoint) {
			return Failed, nil, err
		}
		return "", nil, err
	}
	if err = a.checkReferences(db, l.run.Scope); err != nil {
		if errors.Is(err, ErrDenied) {
			return Failed, nil, err
		}
		return "", nil, err
	}
	var in stepInput
	if decode([]byte(l.step.Input), &in) != nil {
		return Failed, nil, ErrCheckpoint
	}
	t := a.Tasks[in.Task]
	if t == nil || t.Done {
		return Failed, nil, ErrCheckpoint
	}
	role, ok := a.role(t.RoleID)
	if !ok {
		return Failed, nil, ErrCheckpoint
	}
	params, err := role.ModelParams.ChatParams()
	if err != nil {
		return Failed, nil, ErrCheckpoint
	}
	catalog, err := toolruntime.Catalog(db, l.run.WorkspaceID, l.run.UserID, role.MCPBindings)
	if err != nil {
		return Failed, nil, err
	}
	req := llm.Request{
		WorkspaceID: l.run.WorkspaceID, ProviderID: role.ProviderID, ModelID: role.ModelID, ModelParams: params,
		System: role.Prompt, Query: t.Query, Tools: a.tools(t, role, catalog), History: t.History,
	}
	if err := a.attachSkills(db, l.run, role, &req); err != nil {
		return Failed, nil, err
	}
	body, err := json.Marshal(req)
	if err != nil || len(body) > 512<<10 {
		return Failed, nil, errBudget
	}
	timeout, err := role.RoundTimeout()
	if err != nil {
		return Failed, nil, ErrCheckpoint
	}
	round := ctx
	if timeout > 0 {
		var cancel context.CancelFunc
		round, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	generate := s.generate
	if generate == nil {
		generate = llm.GenerateStreamWithThinking
	}
	turn, err := generateTurn(round, db, l, a, req, generate)
	if round.Err() != nil {
		return Failed, nil, round.Err()
	}
	if err != nil {
		if errors.Is(err, ErrLeaseLost) {
			return "", nil, err
		}
		if errors.Is(err, ErrDenied) || errors.Is(err, errBudget) {
			return Failed, nil, err
		}
		return Failed, nil, errModel
	}
	output, err := json.Marshal(turn)
	if err != nil || len(output) > 128<<10 {
		return Failed, nil, errBudget
	}
	if err := a.validateCalls(in.Task, role, turn); err != nil {
		return Failed, nil, err
	}
	l.finalText = turn.Text
	return Succeeded, output, nil
}
