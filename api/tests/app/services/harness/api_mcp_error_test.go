package harness_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/external"
	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/harness"
	"github.com/allotroper/floqex/api/app/services/mcp"
	rt "github.com/allotroper/floqex/api/app/services/toolruntime"
	dbglobal "github.com/allotroper/floqex/api/library/database"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
	"github.com/allotroper/floqex/api/tests/internal/mcpstub"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestHarnessAPIMCPErrorHTTP(t *testing.T) {
	for _, mode := range []string{"sync", "stream", "async", "write", "discovery"} {
		t.Run(mode, func(t *testing.T) { testAPIMCPError(t, database(t), mode) })
	}
}

// The TLS listener serves a working catalog during setup. After publication,
// fail either the worker's live tool check or the approved call itself.
func failingMCP(t *testing.T, db *gorm.DB, mode string, calls *atomic.Int32) (context.Context, mcp.Binding) {
	t.Helper()
	var reviewed atomic.Bool
	network := mcpstub.Network(t, func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID     int
			Method string
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		var result string
		switch q.Method {
		case "server/discover":
			result = `{"supportedVersions":["2026-07-28"],"capabilities":{"tools":{}}}`
		case "tools/list":
			if mode == "discovery" && reviewed.Load() {
				http.Error(w, "工具目录维护中", http.StatusServiceUnavailable)
				return
			}
			result = `{"tools":[{"name":"lookup","description":"find","inputSchema":{"type":"object","properties":{"sku":{"type":"string"}}}}]}`
		case "tools/call":
			calls.Add(1)
			switch mode {
			case "sync":
				w.WriteHeader(http.StatusTooManyRequests)
				fmt.Fprint(w, `{"error":{"message":"搜索配额已用完"},"trace":"private-trace"}`)
				return
			case "stream":
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"error":{"code":-32001,"message":"搜索配额已用完","data":{"sku":"private-arg"}}}`, q.ID)
				return
			default:
				result = `{"isError":true,"content":[{"type":"text","text":"搜索配额已用完"}],"_meta":{"debug":"private-trace"}}`
			}
		default:
			t.Error("unexpected method")
			return
		}
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":%s}`, q.ID, result)
	})
	ctx := mcp.WithClient(t.Context(), mcpclient.NewWithNetwork(network))
	c, err := mcp.Save(ctx, db, "10", "20", "", mcp.ConnectionInput{
		Name: "Search", Endpoint: "https://example.com/mcp", AuthMode: "service", Enabled: new(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := mcp.PreviewSync(ctx, db, "10", "20", c.ID, c.Revision)
	if err != nil {
		t.Fatal(err)
	}
	c, err = mcp.Sync(ctx, db, "10", "20", c.ID, c.Revision, p.PreviewID)
	if err != nil || len(c.Tools) != 1 {
		t.Fatal("catalog", err)
	}
	effect := "read"
	if mode == "write" {
		effect = "write"
	}
	c, err = mcp.Review(ctx, db, "10", "20", c.ID, c.Tools[0].ID, mcp.ReviewInput{
		Revision: c.Revision, Policy: "confirm", Effect: effect, Enabled: new(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	reviewed.Store(true)
	return ctx, mcp.Binding{ConnectionID: c.ID, ToolID: c.Tools[0].ID, ToolVersionID: c.Tools[0].VersionID}
}

func testAPIMCPError(t *testing.T, db *gorm.DB, mode string) {
	old := dbglobal.DB
	dbglobal.DB = db
	t.Cleanup(func() { dbglobal.DB = old })
	if err := db.Exec("UPDATE workspace_has_users SET role='owner' WHERE user_id=20").Error; err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	c := setupTeam(t, db)
	ctx, binding := failingMCP(t, db, mode, &calls)
	c.Async, c.Stream = mode == "async" || mode == "write" || mode == "discovery", mode == "stream"
	c.RootRole.MCPBindings = []mcp.Binding{binding}
	publish(t, db, owner, save(t, db, owner, c))
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		return llm.Turn{Calls: []llm.Call{call("tool", rt.Alias(binding), `{"sku":"private-arg"}`)}}, nil
	})
	key, token := issueAPIKey(t, db, apikey.ScopeRun, apikey.ScopeRunsRead, apikey.ScopeRunsApprove)
	scope := owner
	scope.UserID = key.ID
	run, err := s.SubmitAPI(ctx, scope, "first", "question")
	if err != nil {
		t.Fatal(err)
	}
	w := worker(s, "worker")
	if ok, err := w.Once(ctx); !ok || err != nil {
		t.Fatal("initial turn", err)
	}
	const runs = "/v1/external/agents/30/runs"
	router := gin.New()
	external.RegisterAgents(router.Group("/v1"))
	request := func(secret, path, body string, status int) harness.APIResult {
		t.Helper()
		method := http.MethodGet
		if body != "" {
			method = http.MethodPost
		}
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		raw := out.Body.String()
		if out.Code != status || out.Header().Get("Cache-Control") != "no-store" ||
			strings.Contains(raw, "private-") || strings.Contains(raw, secret) || strings.Contains(raw, "example.com") {
			t.Fatalf("unsafe or incorrect response HTTP %d, expected %d", out.Code, status)
		}
		if status == http.StatusNotFound || status == http.StatusForbidden {
			if strings.Contains(raw, "error_message") || strings.Contains(raw, "lookup") {
				t.Fatal("failure details visible to an unauthorized key")
			}
			return harness.APIResult{}
		}
		var reply struct {
			Data   harness.APIResult
			Status int
			Type   string
		}
		if c.Stream && path == runs {
			lines := strings.Split(strings.TrimSpace(raw), "\n\n")
			if !strings.HasPrefix(out.Header().Get("Content-Type"), "text/event-stream") ||
				len(lines) != 2 || !strings.Contains(lines[0], "run.started") || strings.Contains(lines[0], "error_message") ||
				json.Unmarshal([]byte(strings.TrimPrefix(lines[1], "data: ")), &reply) != nil || reply.Type != "run.failed" {
				t.Fatal("expected run.started followed by run.failed")
			}
		} else if json.Unmarshal(out.Body.Bytes(), &reply) != nil || (status >= 400) != (reply.Status != 0) {
			t.Fatal("invalid JSON result or business status")
		}
		return reply.Data
	}
	path := runs + "/" + run.RunID
	pending := request(token, path, "", 200)
	if pending.Status != harness.WaitingApproval || len(pending.Approvals) != 1 || pending.APIMCPError != nil || calls.Load() != 0 {
		t.Fatal("expected approval before dispatch")
	}
	step := pending.Approvals[0].ApprovalID
	decision := request(token, path+"/approvals/"+step, `{"command_id":"decision","expected_revision":1,"decision":"approve"}`, 200)
	if decision.Status != rt.Approved || calls.Load() != 0 {
		t.Fatal("incorrect approval receipt")
	}
	wantErr, wantCalls := mcp.ErrUpstream, int32(1)
	wantStatus, wantCode := harness.Failed, "mcp_error"
	wantHTTP, wantMessage := 200, "搜索配额已用完"
	switch mode {
	case "sync":
		wantHTTP = 429
	case "write":
		wantStatus, wantCode = harness.NeedsReconciliation, "write_unconfirmed"
	case "discovery":
		wantErr, wantCalls = mcp.ErrUnavailable, 0
		wantCode, wantHTTP, wantMessage = "mcp_unavailable", 503, "工具目录维护中"
	}
	if ok, err := w.Once(ctx); !ok || !errors.Is(err, wantErr) || strings.Contains(err.Error(), wantMessage) {
		t.Fatal("expected a safe upstream error after approval")
	}
	check := func(got harness.APIResult) {
		t.Helper()
		if got.RunID != run.RunID || got.ConversationID != run.ConversationID || got.Status != wantStatus || got.ErrorCode != wantCode ||
			got.APIMCPError == nil || got.Message != wantMessage || got.ToolName != "lookup" || len(got.Approvals) != 0 || got.Answer != "" ||
			got.HTTPStatus != wantHTTP || (mode == "stream" && (got.RPCCode == nil || *got.RPCCode != -32001)) {
			t.Fatalf("incomplete MCP failure response, status %q, code %q", got.Status, got.ErrorCode)
		}
	}
	check(request(token, path, "", 200))
	_, other := issueAPIKey(t, db, apikey.ScopeRun, apikey.ScopeRunsRead, apikey.ScopeRunsApprove)
	request(other, path, "", 404)
	const replay = `{"query":"question","request_id":"first"}`
	if c.Async {
		setApprovalScopes(t, db, &key, apikey.ScopeRun)
		if got := request(token, runs, replay, 202); got.APIMCPError != nil || got.ErrorCode != "" {
			t.Fatal("async submission bypassed runs:read")
		}
		request(token, path, "", 403)
	} else if c.Stream {
		check(request(token, runs, replay, 200))
	} else {
		check(request(token, runs, replay, 502))
	}
	if calls.Load() != wantCalls {
		t.Fatalf("MCP calls: got %d want %d", calls.Load(), wantCalls)
	}
	var op model.Operation
	if err := db.Where("step_id=?", step).Take(&op).Error; err != nil || strings.Contains(op.Receipt, "private-") {
		t.Fatal("unsafe or missing tool receipt")
	}
	// Older workers persisted the same terminal event with an empty receipt.
	if mode == "sync" {
		if err := db.Model(&op).Update("receipt", "").Error; err != nil {
			t.Fatal(err)
		}
		if got := request(token, path, "", 200); got.Status != wantStatus || got.ErrorCode != wantCode || got.APIMCPError != nil {
			t.Fatal("old run without a diagnostic became unreadable or exposed stale data")
		}
	}
}
