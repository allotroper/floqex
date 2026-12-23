package harness_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	httpagent "github.com/allotroper/floqex/api/app/http/controllers/api/v1/agent"
	model "github.com/allotroper/floqex/api/app/models/harness"
	catalog "github.com/allotroper/floqex/api/app/models/mcp"
	msg "github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	ledger "github.com/allotroper/floqex/api/app/models/toolruntime"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/app/services/mcp"
	rt "github.com/allotroper/floqex/api/app/services/toolruntime"
	dbglobal "github.com/allotroper/floqex/api/library/database"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/allotroper/floqex/api/tests/internal/mcpstub"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type toolFixture struct {
	db       *gorm.DB
	ctx      context.Context
	remote   *mcpstub.Catalog
	bindings map[string]mcp.Binding
	config   cfg.Config
}

func newTools(t *testing.T, db *gorm.DB) *toolFixture {
	t.Helper()
	return newToolsWithLookupPolicy(t, db, "auto")
}

func newToolsWithLookupPolicy(t *testing.T, db *gorm.DB, lookupPolicy string) *toolFixture {
	t.Helper()
	// HTTP approvals revalidate the endpoint without the worker's test client.
	t.Setenv("APPENV_MCP_ALLOWED_HOSTS", "products.example")
	f := &toolFixture{db: db, remote: &mcpstub.Catalog{}, bindings: map[string]mcp.Binding{}, config: setupTeam(t, db)}
	f.ctx = mcp.WithClient(t.Context(), f.remote)
	if err := db.Exec("UPDATE workspace_has_users SET role=CASE WHEN user_id=20 THEN 'owner' ELSE 'member' END").Error; err != nil {
		t.Fatal(err)
	}
	c, err := mcp.Save(f.ctx, db, "10", "20", "", mcp.ConnectionInput{Name: "Products", Endpoint: "https://products.example/mcp", AuthMode: "service", Enabled: new(true)})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := mcp.PreviewSync(f.ctx, db, "10", "20", c.ID, c.Revision)
	if err != nil {
		t.Fatal(err)
	}
	c, err = mcp.Sync(f.ctx, db, "10", "20", c.ID, c.Revision, preview.PreviewID)
	if err != nil || len(c.Tools) != 4 {
		t.Fatal("catalog", err)
	}
	for _, tool := range c.Tools {
		policy := map[string]string{"lookup": lookupPolicy, "save_draft": "confirm", "set_price": "admin", "delete": "deny"}[tool.Name]
		effect := "write"
		if tool.Name == "lookup" {
			effect = "read"
		}
		c, err = mcp.Review(f.ctx, db, "10", "20", c.ID, tool.ID, mcp.ReviewInput{Enabled: new(true), Policy: policy, Effect: effect, Revision: c.Revision})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, tool := range c.Tools {
		f.bindings[tool.Name] = mcp.Binding{ConnectionID: c.ID, ToolID: tool.ID, ToolVersionID: tool.VersionID}
	}
	return f
}

func (f *toolFixture) step(t *testing.T, s *harness.Service) {
	t.Helper()
	if ok, err := worker(s, "worker").Once(f.ctx); !ok || err != nil {
		t.Fatalf("run step %t %v", ok, err)
	}
}
func (f *toolFixture) start(t *testing.T, name string) (*harness.Service, harness.RunView) {
	t.Helper()
	c := f.config
	b := f.bindings[name]
	c.RootRole.MCPBindings = []mcp.Binding{b}
	c = save(t, f.db, owner, c)
	publish(t, f.db, owner, c)
	s := agentService(t, f.db, func(req llm.Request) (llm.Turn, error) {
		if len(req.History) > 0 {
			return llm.Turn{Text: "done"}, nil
		}
		return llm.Turn{Calls: []llm.Call{call("first", rt.Alias(b), `{"sku":"private-arg"}`)}}, nil
	})
	v, err := s.SubmitAgent(f.ctx, member, model.OriginPlaza, harness.Submission{RequestID: "run", Query: "private-query"})
	if err != nil {
		t.Fatal(err)
	}
	f.step(t, s)
	return s, snapshot(t, s, member, v.RunID)
}

func TestHarnessMCPRoleIsolation(t *testing.T) {
	f := newTools(t, database(t))
	c, _ := cfg.NewTemplate("copywriting")
	c.RootRole.ProviderID, c.RootRole.ModelID = "40", "41"
	b := f.bindings["lookup"]
	c.Roles[0].MCPBindings = []mcp.Binding{b}
	c = save(t, f.db, owner, c)
	publish(t, f.db, owner, c)
	alias := rt.Alias(b)
	s := agentService(t, f.db, func(req llm.Request) (llm.Turn, error) {
		switch req.System {
		case c.Roles[0].Prompt:
			if len(req.Tools) != 1 || req.Tools[0].Name != alias {
				t.Fatal("writer missing scoped tool")
			}
			if len(req.History) == 0 {
				return llm.Turn{Calls: []llm.Call{call("lookup", alias, `{"sku":"private-arg"}`)}}, nil
			}
			if req.History[0].Results[0] != "private-receipt-private-arg" {
				t.Fatal("lost receipt")
			}
			return llm.Turn{Text: "draft"}, nil
		case c.Roles[1].Prompt:
			if len(req.Tools) != 0 {
				t.Fatal("editor inherited a tool")
			}
			return llm.Turn{Text: "reviewed"}, nil
		default:
			if len(req.Tools) != 1 || req.Tools[0].Name != "delegate" {
				t.Fatal("unbound parent received MCP")
			}
			switch len(req.History) {
			case 0:
				return llm.Turn{Calls: []llm.Call{delegate("a", "writer", "draft")}}, nil
			case 1:
				return llm.Turn{Calls: []llm.Call{delegate("b", "editor", "review")}}, nil
			default:
				return llm.Turn{Text: "final"}, nil
			}
		}
	})
	input := harness.Submission{RequestID: "submit", Query: "article"}
	v, err := s.SubmitAgent(f.ctx, member, model.OriginPlaza, input)
	if err != nil {
		t.Fatal(err)
	}
	for range 7 {
		f.step(t, s)
	}
	v, err = s.SubmitAgent(f.ctx, member, model.OriginPlaza, input)
	if err != nil || v.Status != harness.Succeeded || v.Answer != "final" || len(v.Steps) != 7 || v.Steps[2].ToolName != "lookup" || v.Steps[2].RoleID != "writer" || f.remote.Calls.Load() != 1 {
		t.Fatal("incorrect outcome", err, v.Status)
	}
	raw, _ := json.Marshal(v)
	if strings.Contains(string(raw), "private-") || strings.Contains(string(raw), "products.example") {
		t.Fatal("public snapshot leaked private data")
	}
	count(t, f.db, &msg.PlazaChatMessage{}, 2)
	count(t, f.db, &ledger.Invocation{}, 1)
}

func TestHarnessMCPBatchValidation(t *testing.T) {
	for _, mode := range []string{"schema", "guessed", "revoked", "revoked_after_queue"} {
		t.Run(mode, func(t *testing.T) {
			f := newTools(t, database(t))
			b := f.bindings["lookup"]
			alias := rt.Alias(b)
			c := team(f.config)
			c.RootRole.MCPBindings = []mcp.Binding{b}
			c = save(t, f.db, owner, c)
			s := agentService(t, f.db, func(req llm.Request) (llm.Turn, error) {
				if mode == "guessed" && req.System != "sub" {
					return llm.Turn{Calls: []llm.Call{delegate("assign", "reviewer", "write")}}, nil
				}
				calls := []llm.Call{call("first", alias, `{"sku":"secret"}`)}
				if mode == "schema" {
					calls = append(calls, call("second", alias, `{"sku":7}`))
				}
				return llm.Turn{Calls: calls}, nil
			})
			v := debug(t, s, c)
			if mode == "guessed" || mode == "revoked_after_queue" {
				f.step(t, s)
			}
			if strings.HasPrefix(mode, "revoked") {
				if err := f.db.Model(&catalog.Connection{}).Where("id=?", b.ConnectionID).Update("enabled", false).Error; err != nil {
					t.Fatal(err)
				}
			}
			_, _ = worker(s, "redacted").Once(f.ctx)
			v = snapshot(t, s, owner, v.RunID)
			if v.Status != harness.Failed || f.remote.Calls.Load() != 0 {
				t.Fatal("unsafe dispatch", v.Status)
			}
			if mode != "revoked_after_queue" {
				count(t, f.db, &ledger.Invocation{}, 0)
			}
		})
	}
}

func TestHarnessMCPBindings(t *testing.T) {
	f := newTools(t, database(t))
	b := f.bindings["lookup"]
	c := f.config
	for _, bad := range [][]mcp.Binding{
		{b, b}, {f.bindings["delete"]},
		{{ConnectionID: "999", ToolID: b.ToolID, ToolVersionID: b.ToolVersionID}},
		{{ConnectionID: b.ConnectionID, ToolID: b.ToolID, ToolVersionID: "invalid"}},
		{{ConnectionID: b.ConnectionID, ToolID: b.ToolID, ToolVersionID: b.ToolVersionID, FollowLatest: true}},
	} {
		c.RootRole.MCPBindings = bad
		if _, err := cfg.Save(f.db, owner, c); !errors.Is(err, cfg.ErrInvalid) {
			t.Fatal("invalid binding saved", err)
		}
	}
	if _, err := f.reviewLookup("confirm", true); err != nil {
		t.Fatal(err)
	}
	latest := mcp.Binding{ConnectionID: b.ConnectionID, ToolID: b.ToolID, FollowLatest: true}
	for _, input := range []mcp.Binding{b, {ConnectionID: b.ConnectionID, ToolID: b.ToolID}, latest} {
		c.RootRole.MCPBindings = []mcp.Binding{input}
		c = save(t, f.db, owner, c)
		if len(c.RootRole.MCPBindings) != 1 || c.RootRole.MCPBindings[0] != latest {
			t.Fatal("saving a tool binding retained a fixed version")
		}
	}
	c.RootRole.MCPBindings = nil
	if _, err := cfg.Save(f.db, owner, c); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatal("legacy save erased binding")
	}
	c.RootRole.MCPBindings = []mcp.Binding{}
	save(t, f.db, owner, c)
}

func TestHarnessMCPApproval(t *testing.T) {
	for _, name := range []string{"save_draft", "set_price"} {
		t.Run(name, func(t *testing.T) {
			f := newTools(t, database(t))
			s, v := f.start(t, name)
			checkApproval(t, f, s, s, v, name)
		})
	}
}

func apiLookupService(t *testing.T, f *toolFixture, b mcp.Binding) *harness.Service {
	t.Helper()
	alias := rt.Alias(b)
	return agentService(t, f.db, func(req llm.Request) (llm.Turn, error) {
		if req.System == "sub" {
			if !hasTool(req, alias) {
				t.Error("child did not receive its reviewed MCP tool")
			}
			if len(req.History) == 0 {
				return llm.Turn{Calls: []llm.Call{call("lookup", alias, `{"sku":"private-arg"}`)}}, nil
			}
			if req.History[0].Results[0] != "private-receipt-private-arg" {
				t.Error("child lost MCP receipt")
			}
			return llm.Turn{Text: "reviewed"}, nil
		}
		if hasTool(req, alias) {
			t.Error("root inherited a child's tool")
		}
		if len(req.History) == 0 {
			return llm.Turn{Calls: []llm.Call{delegate("a", "reviewer", "review")}}, nil
		}
		return llm.Turn{Text: strings.Join(req.History[0].Results, "/")}, nil
	})
}

func pendingAPIApproval(t *testing.T, f *toolFixture, s *harness.Service, scope model.Scope, invocation ledger.Invocation) (string, harness.Decision) {
	t.Helper()
	if result, err := s.APIResult(f.ctx, scope, invocation.RunID); err != nil || result.Status != harness.WaitingApproval || result.Answer != "" {
		t.Fatal("approval did not suspend the API run", err, result.Status)
	}
	if worked, err := worker(s, "waiting").Once(f.ctx); err != nil || worked || f.remote.Calls.Load() != 0 {
		t.Fatal("MCP ran before approval", err)
	}
	actor := member.UserID
	cmd := harness.Decision{CommandID: "decide", Decision: "approve", ExpectedRevision: invocation.Revision}
	if invocation.Policy == "admin" {
		actor = owner.UserID
	} else if _, err := s.Decide(f.ctx, invocation.WorkspaceID, owner.UserID, invocation.StepID, cmd); !errors.Is(err, harness.ErrDenied) {
		t.Fatal("app creator confirmed for a different issuer", err)
	}
	items, err := s.Approvals(f.ctx, invocation.WorkspaceID, actor)
	if err != nil || len(items) != 1 || items[0].ID != invocation.StepID || !items[0].CanApprove || items[0].Origin != model.OriginAPI {
		t.Fatal("missing API approval in member inbox", err)
	}
	raw, _ := json.Marshal(items)
	if strings.Contains(string(raw), "private-") {
		t.Fatal("approval leaked private content")
	}
	return actor, cmd
}

func testHarnessAPIMCP(t *testing.T) {
	for _, tc := range []struct{ name, policy string }{
		{"automatic", "auto"}, {"system", "confirm"}, {"administrator", "admin"},
		{"rejected", "confirm"}, {"revoked", "confirm"}, {"revoked_pending", "confirm"}, {"expired", "confirm"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newToolsWithLookupPolicy(t, database(t), tc.policy)
			b := f.bindings["lookup"]
			if tc.name == "system" {
				if err := f.db.Model(&catalog.Connection{}).Where("id=?", b.ConnectionID).Update("workspace_id", mcp.SystemWorkspaceID).Error; err != nil {
					t.Fatal(err)
				}
			}
			c := team(f.config)
			c.Roles[0].MCPBindings = []mcp.Binding{b}
			publish(t, f.db, owner, save(t, f.db, owner, c))
			// Neither the app creator nor the key ID is the member who issued this key.
			if err := f.db.Exec("UPDATE workspace_has_users SET role='manager' WHERE user_id=?", member.UserID).Error; err != nil {
				t.Fatal(err)
			}
			key, _ := issueAPIKeyFor(t, f.db, member.UserID, apikey.ScopeRun, apikey.ScopeRunsRead)
			scope := member
			scope.UserID = key.ID
			s := apiLookupService(t, f, b)
			run, err := s.SubmitAPI(f.ctx, scope, "api", "private-query")
			if err != nil {
				t.Fatal(err)
			}
			f.step(t, s)
			f.step(t, s)
			var invocation ledger.Invocation
			if err := f.db.Where("run_id=?", run.RunID).Take(&invocation).Error; err != nil || invocation.UserID != member.UserID || invocation.RoleID != "reviewer" || invocation.Policy != tc.policy {
				t.Fatal("wrong invocation identity or policy", err)
			}
			if tc.policy != "auto" {
				actor, cmd := pendingAPIApproval(t, f, s, scope, invocation)
				decide := func() error {
					_, err := s.Decide(f.ctx, scope.WorkspaceID, actor, invocation.StepID, cmd)
					return err
				}
				revoke := func() {
					t.Helper()
					if err := apikey.Revoke(f.db, scope.WorkspaceID, member.UserID, key.ID, key.Revision); err != nil {
						t.Fatal(err)
					}
				}
				switch tc.name {
				case "rejected":
					cmd.Decision = "reject"
					if err := decide(); err != nil {
						t.Fatal(err)
					}
					if result, err := s.APIResult(f.ctx, scope, run.RunID); err != nil || result.Status != harness.Failed || result.ErrorCode != "approval_rejected" || f.remote.Calls.Load() != 0 {
						t.Fatal("API run escaped rejection", err, result.Status)
					}
					return
				case "revoked_pending", "expired":
					revoke()
					want, code := rt.Revoked, "access_denied"
					if tc.name == "expired" {
						want, code = rt.Expired, "approval_expired"
						if err := f.db.Model(&ledger.Invocation{}).Where("step_id=?", invocation.StepID).Update("expires_at", 0).Error; err != nil {
							t.Fatal(err)
						}
						f.step(t, s)
					} else if err := decide(); !errors.Is(err, harness.ErrConflict) {
						t.Fatal("approval accepted a revoked key", err)
					}
					var stopped model.Run
					if err := f.db.Where("id=?", run.RunID).Take(&stopped).Error; err != nil || stopped.Status != harness.Failed || stopped.ErrorCode != code || f.remote.Calls.Load() != 0 {
						t.Fatal("pending run did not terminate safely", err, stopped.Status, stopped.ErrorCode)
					}
					if err := f.db.Where("step_id=?", invocation.StepID).Take(&invocation).Error; err != nil || invocation.Approval != want {
						t.Fatal("stale approval", err, invocation.Approval)
					}
					return
				}
				if err := decide(); err != nil {
					t.Fatal(err)
				}
				if tc.name == "revoked" {
					revoke()
					if _, err := worker(s, "revoked").Once(f.ctx); !errors.Is(err, harness.ErrDenied) || f.remote.Calls.Load() != 0 {
						t.Fatal("MCP ignored API key revocation", err)
					}
					return
				}
			}
			for range 3 {
				f.step(t, s)
			}
			if result, err := s.APIResult(f.ctx, scope, run.RunID); err != nil || result.Status != harness.Succeeded || result.Answer != "reviewed" || f.remote.Calls.Load() != 1 {
				t.Fatal("MCP did not complete exactly once", err, result.Status, result.ErrorCode)
			}
			other, _ := issueAPIKeyFor(t, f.db, member.UserID, apikey.ScopeRun, apikey.ScopeRunsRead)
			scope.UserID = other.ID
			if _, err := s.APIResult(f.ctx, scope, run.RunID); !errors.Is(err, harness.ErrDenied) {
				t.Fatal("another key from the issuer read the result", err)
			}
			if _, err := s.Snapshot(f.ctx, member, run.RunID); !errors.Is(err, harness.ErrDenied) {
				t.Fatal("approval exposed a key-owned run to the issuer", err)
			}
		})
	}
}

func checkApproval(t *testing.T, f *toolFixture, s, second *harness.Service, v harness.RunView, name string) {
	t.Helper()
	actor, other := "21", "20"
	if name == "set_price" {
		actor, other = other, actor
	}
	if v.Status != harness.WaitingApproval || len(v.Steps) != 2 || v.Steps[1].CanApprove != (actor == "21") {
		t.Fatal("approval state", v.Status, v.ErrorCode)
	}
	if ok, err := worker(s, "idle").Once(f.ctx); ok || err != nil {
		t.Fatal("pending work claimed", err)
	}
	items, err := s.Approvals(f.ctx, "10", actor)
	if err != nil || len(items) != 1 || len(items[0].ArgumentKeys) != 1 || items[0].ArgumentKeys[0] != "sku" {
		t.Fatal("inbox", err)
	}
	raw, _ := json.Marshal(items)
	if strings.Contains(string(raw), "private-") {
		t.Fatal("leaked private data")
	}
	if _, err := s.Snapshot(f.ctx, owner, v.RunID); !errors.Is(err, harness.ErrDenied) {
		t.Fatal("admin read private run")
	}
	id := items[0].ID
	cmd := harness.Decision{CommandID: "approve", Decision: "approve", ExpectedRevision: 1}
	if _, err := s.Decide(f.ctx, "10", other, id, cmd); !errors.Is(err, harness.ErrDenied) {
		t.Fatal("wrong approver")
	}
	if _, err := s.Decide(f.ctx, "11", actor, id, cmd); !errors.Is(err, harness.ErrDenied) {
		t.Fatal("wrong workspace")
	}
	if _, err := s.Control(f.ctx, member, v.RunID, harness.Command{CommandID: "bypass", Action: "resume", ExpectedRevision: v.Revision}); !errors.Is(err, harness.ErrConflict) {
		t.Fatal("resume bypass")
	}
	v, err = s.Control(f.ctx, member, v.RunID, harness.Command{CommandID: "pause", Action: "pause", ExpectedRevision: v.Revision})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	for token, s := range map[string]*harness.Service{"a": s, "b": second} {
		go func() {
			d := cmd
			d.CommandID = token
			_, err := s.Decide(f.ctx, "10", actor, id, d)
			if err == nil {
				_, err = s.Decide(f.ctx, "10", actor, id, d)
			}
			done <- err
		}()
	}
	a, b := <-done, <-done
	if !(a == nil && errors.Is(b, harness.ErrConflict) || b == nil && errors.Is(a, harness.ErrConflict)) {
		t.Fatal("concurrent approval", a, b)
	}
	v = snapshot(t, s, member, v.RunID)
	if v.Status != harness.Paused {
		t.Fatal("auto resumed")
	}
	if ok, err := worker(s, "paused").Once(f.ctx); ok || err != nil {
		t.Fatal("paused approval dispatched", err)
	}
	if _, err = s.Control(f.ctx, member, v.RunID, harness.Command{CommandID: "resume", Action: "resume", ExpectedRevision: v.Revision}); err != nil {
		t.Fatal(err)
	}
	f.step(t, s)
	f.step(t, s)
	v = snapshot(t, s, member, v.RunID)
	if v.Status != harness.Succeeded || f.remote.Calls.Load() != 1 {
		t.Fatal("approval did not execute once", v.Status, v.ErrorCode)
	}
}

func TestHarnessMCPWriteRecovery(t *testing.T) {
	for _, mode := range []string{"lost", "crash", "cancel", "preflight_cancel"} {
		t.Run(mode, func(t *testing.T) {
			f := newTools(t, database(t))
			s, v := f.start(t, "save_draft")
			if _, err := s.Decide(f.ctx, "10", "21", v.Steps[1].ApprovalID, harness.Decision{CommandID: "ok", ExpectedRevision: 1, Decision: "approve"}); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(f.ctx)
			defer cancel()
			interrupt := func() {
				current := snapshot(t, s, member, v.RunID)
				if _, err := s.Control(f.ctx, member, v.RunID, harness.Command{CommandID: "cancel", Action: "cancel", ExpectedRevision: current.Revision}); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "preflight_cancel" {
				f.remote.BeforeCall = interrupt
			}
			f.remote.Dispatch = func(context.Context, string, string) (string, error) {
				if mode == "crash" {
					cancel()
				}
				if mode == "cancel" {
					interrupt()
				}
				return "", errors.New("remote committed, response lost")
			}
			_, _ = worker(s, "lost").Once(ctx)
			if mode == "crash" {
				expire(t, f.db)
				_, _ = worker(s, "replacement").Once(f.ctx)
			}
			if ok, err := worker(s, "idle").Once(f.ctx); ok || err != nil {
				t.Fatal("unexpected replay", err)
			}
			v = snapshot(t, s, member, v.RunID)
			if mode == "preflight_cancel" {
				if v.Status != harness.Canceled || f.remote.Calls.Load() != 0 {
					t.Fatal("canceled during preflight")
				}
			} else if f.remote.Calls.Load() != 1 || v.Status != harness.NeedsReconciliation || v.Steps[1].OperationID == "" {
				t.Fatal("missing operation or duplicate write", v.Status, v.ErrorCode)
			}
		})
	}
}

func TestHarnessMCPApprovalStops(t *testing.T) {
	for _, action := range []string{"reject", "expire", "cancel", "disabled", "demoted"} {
		t.Run(action, func(t *testing.T) {
			f := newTools(t, database(t))
			s, v := f.start(t, "set_price")
			id := v.Steps[1].ApprovalID
			decide := func(decision string) error {
				_, err := s.Decide(f.ctx, "10", "20", id, harness.Decision{CommandID: "cmd", Decision: decision, ExpectedRevision: 1})
				return err
			}
			switch action {
			case "reject":
				if err := decide("reject"); err != nil {
					t.Fatal(err)
				}
			case "expire":
				if err := f.db.Model(&ledger.Invocation{}).Where("step_id=?", id).Update("expires_at", time.Now().Unix()-5).Error; err != nil {
					t.Fatal(err)
				}
				f.step(t, s)
			case "cancel":
				if _, err := s.Control(f.ctx, member, v.RunID, harness.Command{CommandID: "cancel", Action: "cancel", ExpectedRevision: v.Revision}); err != nil {
					t.Fatal(err)
				}
			case "disabled":
				if err := f.db.Model(&catalog.Connection{}).Where("workspace_id=?", 10).Update("enabled", false).Error; err != nil {
					t.Fatal(err)
				}
			case "demoted":
				if err := decide("approve"); err != nil {
					t.Fatal(err)
				}
				if err := f.db.Exec("UPDATE workspace_has_users SET role='member' WHERE user_id=20").Error; err != nil {
					t.Fatal(err)
				}
			}
			if err := decide("approve"); err == nil {
				t.Fatal("approval succeeded after rejection or revocation")
			}
			_, _ = worker(s, "stopped").Once(f.ctx)
			v = snapshot(t, s, member, v.RunID)
			if v.Status != harness.Canceled && v.Status != harness.Failed || f.remote.Calls.Load() != 0 {
				t.Fatal("approval escaped", action, v.Status, v.ErrorCode)
			}
		})
	}
}

func TestHarnessMCPParallelJoin(t *testing.T) {
	f := newTools(t, database(t))
	b := f.bindings["lookup"]
	alias := rt.Alias(b)
	c := team(f.config)
	c.RootRole.MCPBindings = []mcp.Binding{b}
	c = save(t, f.db, owner, c)
	s := agentService(t, f.db, func(req llm.Request) (llm.Turn, error) {
		if req.System == "sub" {
			return llm.Turn{Text: "reviewed"}, nil
		}
		if len(req.History) == 0 {
			return llm.Turn{Calls: []llm.Call{
				call("a", alias, `{"sku":"one"}`), delegate("b", "reviewer", "review"), call("c", alias, `{"sku":"two"}`),
			}}, nil
		}
		if len(req.History) != 1 || strings.Join(req.History[0].Results, ",") != "one,reviewed,two" {
			t.Error("lost slot order")
		}
		return llm.Turn{Text: "complete"}, nil
	})
	v := debug(t, s, c)
	f.step(t, s)
	start, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	f.remote.Dispatch = func(ctx context.Context, _ string, sku string) (string, error) {
		if sku == "one" {
			close(start)
			select {
			case <-release:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		return sku, nil
	}
	done := make(chan error, 1)
	go func() { _, err := worker(s, "first").Once(f.ctx); done <- err }()
	select {
	case <-start:
	case <-time.After(5 * time.Second):
		t.Fatal("no parallel worker")
	case err := <-done:
		t.Fatalf("early finish %v", err)
	}
	f.step(t, s)
	f.step(t, s)
	if current := snapshot(t, s, owner, v.RunID); current.Status != harness.Running || len(current.Steps) != 4 {
		t.Fatal("early continuation")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	f.step(t, s)
	if current := snapshot(t, s, owner, v.RunID); current.Answer != "complete" || len(current.Steps) != 5 || f.remote.Calls.Load() != 2 {
		t.Fatal("missing or repeated continuation")
	}
	count(t, f.db, &ledger.Invocation{}, 2)
}

func TestHarnessMCPApprovalHTTP(t *testing.T) {
	f := newTools(t, database(t))
	_, v := f.start(t, "set_price")
	prior := dbglobal.DB
	dbglobal.DB = f.db
	t.Cleanup(func() { dbglobal.DB = prior })
	router := gin.New()
	group := router.Group("/:workspace_id")
	group.Use(func(c *gin.Context) { c.Set("current_user_id", c.GetHeader("user")) })
	group.GET("/approvals", httpagent.Approvals)
	group.POST("/approvals/:id/decisions", httpagent.Decide)
	group.POST("/apps/:app_id/runs/:run_id/events", httpagent.Events)
	request := func(user, method, path, body string, code int) string {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/10/"+path, strings.NewReader(body))
		req.Header.Set("user", user)
		router.ServeHTTP(w, req)
		text := w.Body.String()
		if w.Code != code || strings.Contains(text, "private-arg") || strings.Contains(text, "products.example") || strings.Contains(text, "private prompt") {
			t.Fatalf("unsafe response or wrong status %d, expected %d", w.Code, code)
		}
		return text
	}
	id := v.Steps[1].ApprovalID
	inbox := request("20", http.MethodGet, "approvals", "", 200)
	if strings.Contains(inbox, "private-query") || !strings.Contains(inbox, id) {
		t.Fatal("approval leaked query or missing")
	}
	stream := request("21", http.MethodPost, "apps/30/runs/"+v.RunID+"/events", `{"stream":true}`, 200)
	if !strings.Contains(stream, "waiting_approval") || !strings.Contains(stream, "set_price") || !strings.Contains(stream, "run.snapshot") {
		t.Fatal("missing approval snapshot")
	}
	path := "approvals/" + id + "/decisions"
	const payload = `{"command_id":"approve","decision":"approve","expected_revision":1}`
	request("21", http.MethodPost, path, payload, 404)
	for range 2 {
		request("20", http.MethodPost, path, payload, 200)
	}
	request("20", http.MethodPost, path, strings.Replace(payload, "approve", "reject", 2), 409)
	if f.remote.Calls.Load() != 0 {
		t.Fatal("HTTP handler dispatched before worker claim")
	}
}
