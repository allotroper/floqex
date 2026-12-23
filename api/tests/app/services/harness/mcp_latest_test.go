package harness_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	model "github.com/allotroper/floqex/api/app/models/harness"
	ledger "github.com/allotroper/floqex/api/app/models/toolruntime"
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/app/services/mcp"
	rt "github.com/allotroper/floqex/api/app/services/toolruntime"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
)

// Simulate historical rows after saving and publishing, bypassing any
// normalization on write. Running the team must not rewrite either row.
func (f *toolFixture) legacyLookup(t *testing.T) int64 {
	t.Helper()
	b := f.bindings["lookup"]
	c := f.config
	c.RootRole.MCPBindings = []mcp.Binding{b}
	c = save(t, f.db, owner, c)
	version := publish(t, f.db, owner, c)
	c.RootRole.MCPBindings = []mcp.Binding{b}
	raw, err := json.Marshal(c)
	if err != nil || b.ToolVersionID == "" || !strings.Contains(string(raw), `"tool_version_id":"`+b.ToolVersionID+`"`) ||
		strings.Contains(string(raw), `"follow_latest":true`) {
		t.Fatal("expected a pinned legacy binding", err)
	}
	if err := f.db.Exec("UPDATE harness_drafts SET config=? WHERE app_id=?", string(raw), owner.AppID).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Exec("UPDATE core_app_versions SET snapshot=? WHERE id=?", string(raw), version.VersionID).Error; err != nil {
		t.Fatal(err)
	}
	unchanged := func() {
		t.Helper()
		var n int64
		err := f.db.Raw(`SELECT count(*) FROM harness_drafts d JOIN core_app_versions v ON d.app_id=v.app_id
			WHERE v.id=? AND d.config=? AND v.snapshot=?`, version.VersionID, string(raw), string(raw)).Scan(&n).Error
		if err != nil || n != 1 {
			t.Error("historical draft or release changed", err)
		}
	}
	unchanged()
	t.Cleanup(unchanged)
	return c.Revision
}

func (f *toolFixture) reviewLookup(policy string, enabled bool) (string, error) {
	return f.reviewLookupWithEffect(policy, "read", enabled)
}

func (f *toolFixture) reviewLookupWithEffect(policy, effect string, enabled bool) (string, error) {
	b := f.bindings["lookup"]
	catalog, err := mcp.List(f.db, owner.WorkspaceID, owner.UserID)
	if err != nil {
		return "", err
	}
	if len(catalog.Connections) != 1 || catalog.Connections[0].ID != b.ConnectionID {
		return "", errors.New("missing fixture connection")
	}
	c, err := mcp.Review(f.ctx, f.db, owner.WorkspaceID, owner.UserID, b.ConnectionID, b.ToolID, mcp.ReviewInput{
		Revision: catalog.Connections[0].Revision, Policy: policy, Effect: effect, Enabled: &enabled,
	})
	if err != nil {
		return "", err
	}
	for _, tool := range c.Tools {
		if tool.ID == b.ToolID && tool.VersionID != b.ToolVersionID && tool.Policy == policy && tool.Effect == effect && tool.Enabled == enabled {
			return tool.VersionID, nil
		}
	}
	return "", errors.New("expected a new lookup version")
}

func (f *toolFixture) lookupAgent(t *testing.T, duringGeneration func()) *harness.Service {
	alias := rt.Alias(f.bindings["lookup"])
	return agentService(t, f.db, func(req llm.Request) (llm.Turn, error) {
		if !hasTool(req, alias) {
			t.Error("missing bound tool")
		}
		if len(req.History) == 0 {
			if duringGeneration != nil {
				duringGeneration()
			}
			return llm.Turn{Calls: []llm.Call{call("lookup", alias, `{"sku":"private-arg"}`)}}, nil
		}
		return llm.Turn{Text: "done"}, nil
	})
}

func TestHarnessMCPLatestPolicy(t *testing.T) {
	t.Run("api_read_to_write", testMCPWriteAfterPublish)
	t.Run("connection_replaced", testReplacedMCPConnection)
	for _, tc := range []struct {
		name, origin, previous, current string
		queued                          bool
	}{
		{"api", model.OriginAPI, "confirm", "auto", false},
		{"plaza", model.OriginPlaza, "auto", "confirm", false},
		{"debug", model.OriginDebug, "confirm", "auto", false},
		{"queued", model.OriginAPI, "auto", "confirm", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newToolsWithLookupPolicy(t, database(t), tc.previous)
			revision := f.legacyLookup(t)
			s := f.lookupAgent(t, nil)
			change := func() string {
				t.Helper()
				version, err := f.reviewLookup(tc.current, true)
				if err != nil {
					t.Fatal(err)
				}
				return version
			}
			var latest, id string
			if !tc.queued {
				latest = change()
			}
			actor := owner
			if tc.origin == model.OriginAPI {
				v, err := s.SubmitAPI(f.ctx, newAPIKey(t, f.db), "latest", "lookup")
				if err != nil {
					t.Fatal(err)
				}
				id = v.RunID
			} else {
				if tc.origin == model.OriginPlaza {
					actor, revision = member, 0
				}
				v, err := s.SubmitAgent(f.ctx, actor, tc.origin, harness.Submission{RequestID: "latest", Query: "lookup", DraftRevision: revision})
				if err != nil {
					t.Fatal(err)
				}
				id = v.RunID
			}
			if tc.queued {
				latest = change()
			}
			f.step(t, s)
			var v ledger.Invocation
			if err := f.db.Where("run_id=?", id).Take(&v).Error; err != nil || v.Policy != tc.current || v.ToolVersionID != latest || f.remote.Calls.Load() != 0 {
				t.Fatal("new invocation did not bind the latest reviewed version", err)
			}
			if tc.current == "confirm" {
				if v.Approval != rt.Pending {
					t.Fatal("old automatic policy bypassed confirmation")
				}
				if _, err := s.Decide(f.ctx, owner.WorkspaceID, actor.UserID, v.StepID, harness.Decision{Decision: "approve", CommandID: "ok", ExpectedRevision: v.Revision}); err != nil {
					t.Fatal(err)
				}
			}
			f.step(t, s)
			f.step(t, s)
			var run model.Run
			if err := f.db.Where("id=?", id).Take(&run).Error; err != nil || run.Status != harness.Succeeded || f.remote.Calls.Load() != 1 {
				t.Fatal("latest tool did not complete exactly once", run.Status, err)
			}
			if tc.origin == model.OriginDebug {
				c, err := cfg.Get(f.db, owner)
				if err != nil || c.Revision != revision || len(c.RootRole.MCPBindings) != 1 ||
					!c.RootRole.MCPBindings[0].FollowLatest || c.RootRole.MCPBindings[0].ToolVersionID != "" {
					t.Fatal("draft editor still receives an obsolete binding", err)
				}
			}
		})
	}
	for _, tc := range []struct {
		name, policy string
		enabled      bool
	}{{"disabled", "auto", false}, {"deny", "deny", true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTools(t, database(t))
			f.legacyLookup(t)
			if _, err := f.reviewLookup(tc.policy, tc.enabled); err != nil {
				t.Fatal(err)
			}
			s := f.lookupAgent(t, nil)
			if _, err := s.SubmitAPI(f.ctx, newAPIKey(t, f.db), "denied", "lookup"); !errors.Is(err, cfg.ErrInvalid) {
				t.Fatal("a historical binding bypassed a disabled or denied tool", err)
			}
			count(t, f.db, &model.Run{}, 0)
		})
	}
	for _, stage := range []string{"generating", "pending", "queued_call", "approved"} {
		t.Run(stage, func(t *testing.T) { testStaleLookup(t, stage) })
	}
}

func testMCPWriteAfterPublish(t *testing.T) {
	f := newTools(t, database(t))
	b := f.bindings["lookup"]
	c := f.config
	c.Stream, c.IncludeSteps = true, new(true)
	c.RootRole.MCPBindings = []mcp.Binding{b.Latest()}
	publish(t, f.db, owner, save(t, f.db, owner, c))
	client := newStepsClient(t, f.db, true)

	// Only the effect changes. Keep the same tool ID, API key and release.
	version, err := f.reviewLookupWithEffect("auto", "write", true)
	if err != nil {
		t.Fatal(err)
	}
	stream := client.stream(t, "", stepsQuestion)
	start := client.next(t, stream, "")
	if start.Type != "run.started" {
		t.Fatal("the existing release did not start after a write policy change")
	}
	s := f.lookupAgent(t, nil)
	for range 3 {
		f.step(t, s)
	}
	for {
		e := client.next(t, stream, start.ID)
		if e.Type == "run.snapshot" || e.Type == "step.delta" {
			continue
		}
		if e.Type != "run.completed" || e.Data.Status != harness.Succeeded || e.Data.Answer != "done" {
			t.Fatalf("expected a successful response, got %s %s", e.Type, e.Data.Status)
		}
		break
	}
	var v ledger.Invocation
	if err := f.db.Where("run_id=?", start.ID).Take(&v).Error; err != nil || v.ToolID != b.ToolID ||
		v.ToolVersionID != version || v.Policy != "auto" || v.Effect != "write" ||
		v.DispatchState != harness.Succeeded || f.remote.Calls.Load() != 1 {
		t.Fatal("the original tool did not execute exactly once with its new write policy", err)
	}
}

func testReplacedMCPConnection(t *testing.T) {
	f := newTools(t, database(t))
	old := f.bindings["lookup"]
	c := f.config
	c.Async = true
	c.RootRole.MCPBindings = []mcp.Binding{old.Latest()}
	c = save(t, f.db, owner, c)
	publish(t, f.db, owner, c)
	client := newStepsClient(t, f.db, false)

	// Replacement credentials or endpoints invalidate the original grants,
	// even when discovery returns an identical tool name and schema.
	catalog, err := mcp.List(f.db, owner.WorkspaceID, owner.UserID)
	if err != nil || len(catalog.Connections) != 1 {
		t.Fatal("missing fixture connection", err)
	}
	conn, err := mcp.Save(f.ctx, f.db, owner.WorkspaceID, owner.UserID, old.ConnectionID, mcp.ConnectionInput{
		Revision: catalog.Connections[0].Revision, Name: "Products", Endpoint: "https://products.example/new",
		AuthMode: "service", Enabled: new(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := mcp.PreviewSync(f.ctx, f.db, owner.WorkspaceID, owner.UserID, conn.ID, conn.Revision)
	if err != nil {
		t.Fatal(err)
	}
	conn, err = mcp.Sync(f.ctx, f.db, owner.WorkspaceID, owner.UserID, conn.ID, conn.Revision, preview.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	var replacement mcp.Binding
	for _, tool := range conn.Tools {
		if tool.Name == "lookup" {
			replacement = mcp.Binding{ConnectionID: conn.ID, ToolID: tool.ID, FollowLatest: true}
		}
	}
	if replacement.ToolID == "" || replacement.ToolID == old.ToolID {
		t.Fatal("reset reused the previous grant")
	}
	_, err = mcp.Review(f.ctx, f.db, owner.WorkspaceID, owner.UserID, conn.ID, replacement.ToolID,
		mcp.ReviewInput{Revision: conn.Revision, Policy: "auto", Effect: "read", Enabled: new(true)})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(client.request(t, "", stepsQuestion, false, http.StatusUnprocessableEntity))
	if err != nil {
		t.Fatal(err)
	}
	client.check(t, string(raw))
	var result struct {
		Status  int
		Message string
	}
	if json.Unmarshal(raw, &result) != nil || result.Status != 1 || !strings.Contains(result.Message, "MCP") ||
		!strings.Contains(result.Message, "重新绑定") || !strings.Contains(result.Message, "发布") ||
		strings.Contains(string(raw), old.ToolID) || strings.Contains(string(raw), "lookup") {
		t.Fatal("expected actionable MCP binding guidance without private tool details")
	}
	count(t, f.db, &model.Run{}, 0)
	if f.remote.Calls.Load() != 0 {
		t.Fatal("stale binding dispatched a tool")
	}
	c.RootRole.MCPBindings = []mcp.Binding{replacement}
	c = save(t, f.db, owner, c)
	client.json(t, "", stepsQuestion, http.StatusUnprocessableEntity)
	publish(t, f.db, owner, c)
	if client.json(t, "", stepsQuestion, http.StatusAccepted).Status != harness.Queued {
		t.Fatal("rebound release did not accept the request")
	}
	count(t, f.db, &model.Run{}, 1)
}

// Once a model has seen a tool, neither its returned arguments nor an
// existing decision may silently authorize a different reviewed version.
func testStaleLookup(t *testing.T, stage string) {
	before, after := "confirm", "auto"
	if stage == "queued_call" {
		before, after = "auto", "confirm"
	}
	f := newToolsWithLookupPolicy(t, database(t), before)
	f.legacyLookup(t)
	scope := newAPIKey(t, f.db)
	s := f.lookupAgent(t, func() {
		if stage == "generating" {
			if _, err := f.reviewLookup(after, true); err != nil {
				t.Error(err)
			}
		}
	})
	run, err := s.SubmitAPI(f.ctx, scope, "stale", "lookup")
	if err != nil {
		t.Fatal(err)
	}
	if stage == "generating" {
		if ok, err := worker(s, "generating").Once(f.ctx); !ok || err != nil && !errors.Is(err, mcp.ErrDenied) {
			t.Fatal("unexpected model step outcome", err)
		}
		count(t, f.db, &ledger.Invocation{}, 0)
	} else {
		f.step(t, s)
		var v ledger.Invocation
		if err := f.db.Where("run_id=?", run.RunID).Take(&v).Error; err != nil || v.Policy != before || v.ToolVersionID != f.bindings["lookup"].ToolVersionID {
			t.Fatal("missing original invocation", err)
		}
		approve := func() error {
			_, err := s.Decide(f.ctx, owner.WorkspaceID, owner.UserID, v.StepID, harness.Decision{Decision: "approve", CommandID: "ok", ExpectedRevision: v.Revision})
			return err
		}
		if stage == "approved" {
			if err := approve(); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := f.reviewLookup(after, true); err != nil {
			t.Fatal(err)
		}
		if stage == "pending" {
			if err := approve(); !errors.Is(err, harness.ErrConflict) {
				t.Fatal("stale confirmation was accepted", err)
			}
		} else {
			// Even restoring the previous policy creates a different version.
			if stage == "approved" {
				if _, err := f.reviewLookup(before, true); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := worker(s, "stale").Once(f.ctx); !errors.Is(err, mcp.ErrDenied) {
				t.Fatal("stale dispatch did not fail closed", err)
			}
		}
	}
	result, err := s.APIResult(f.ctx, scope, run.RunID)
	if err != nil || result.Status != harness.Failed || result.ErrorCode != "mcp_unavailable" || f.remote.Calls.Load() != 0 {
		t.Fatal("stale tool must fail before external dispatch", result.Status, result.ErrorCode, err)
	}
}
