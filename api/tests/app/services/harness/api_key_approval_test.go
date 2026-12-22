package harness_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/external"
	ledger "github.com/allotroper/floqex/api/app/models/toolruntime"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/harness"
	"github.com/allotroper/floqex/api/app/services/mcp"
	rt "github.com/allotroper/floqex/api/app/services/toolruntime"
	dbglobal "github.com/allotroper/floqex/api/library/database"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestHarnessAPIKeyApproval(t *testing.T) {
	for _, scenario := range []string{"approve", "reject", "admin", "expired", "revoked"} {
		t.Run(scenario, func(t *testing.T) { testAPIKeyApproval(t, database(t), scenario) })
	}
}

func setApprovalScopes(t *testing.T, db *gorm.DB, key *apikey.View, scopes ...string) {
	t.Helper()
	updated, err := apikey.Update(db, owner.WorkspaceID, owner.UserID, key.ID, apikey.Input{
		Name: key.Name, Revision: key.Revision, Enabled: new(true), AppIDs: key.AppIDs, Scopes: scopes,
	})
	if err != nil {
		t.Fatal(err)
	}
	*key = updated
}

func testAPIKeyApproval(t *testing.T, db *gorm.DB, scenario string) {
	previous := dbglobal.DB
	dbglobal.DB = db
	t.Cleanup(func() { dbglobal.DB = previous })
	f := newTools(t, db)
	tool, policy := "save_draft", "confirm"
	if scenario == "admin" {
		tool, policy = "set_price", "admin"
	}
	b := f.bindings[tool]
	c := f.config
	c.Async, c.Stream = true, false
	c.RootRole.MCPBindings = []mcp.Binding{b}
	publish(t, db, owner, save(t, db, owner, c))
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		if len(req.History) == 0 {
			return llm.Turn{Calls: []llm.Call{call("tool", rt.Alias(b), `{"sku":"private-value"}`)}}, nil
		}
		return llm.Turn{Text: "done"}, nil
	})
	key, token := issueAPIKey(t, db, apikey.ScopeRun, apikey.ScopeRunsRead)
	router := gin.New()
	external.RegisterAgents(router.Group("/v1"))
	type data struct {
		harness.APIResult
		ApprovalID string `json:"approval_id"`
	}
	request := func(secret, path, body string, code int) data {
		t.Helper()
		method := http.MethodGet
		if body != "" {
			method = http.MethodPost
		}
		ctx, cancel := context.WithTimeout(f.ctx, 5*time.Second)
		defer cancel()
		req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var reply struct {
			Data   data
			Status int
		}
		raw := w.Body.String()
		if w.Code != code || w.Header().Get("Cache-Control") != "no-store" ||
			strings.Contains(raw, "private-") || strings.Contains(raw, "products.example") || strings.Contains(raw, secret) ||
			strings.Contains(raw, "credential_fingerprint") || strings.Contains(raw, "argument_salt") ||
			(code >= 400 && (strings.Contains(raw, "approval_id") || strings.Contains(raw, tool))) ||
			(code < 400 && (json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.Status != 0)) {
			t.Errorf("unsafe or invalid %s response, HTTP %d, want %d", method, w.Code, code)
		}
		return reply.Data
	}

	const runs = "/v1/external/agents/30/runs"
	run := request(token, runs, `{"query":"private-question"}`, 202)
	f.step(t, s)
	path := runs + "/" + run.RunID
	// The run receipt is the only external source of approval details.
	if got := request(token, path, "", 200); got.Status != harness.WaitingApproval || len(got.Approvals) != 0 {
		t.Fatal("read-only access exposed MCP approval details")
	}
	setApprovalScopes(t, db, &key, apikey.ScopeRun, apikey.ScopeRunsRead, apikey.ScopeRunsApprove)
	pending := request(token, path, "", 200)
	if pending.RunID != run.RunID || pending.Status != harness.WaitingApproval || len(pending.Approvals) != 1 {
		t.Fatal("missing pending approval")
	}
	item := pending.Approvals[0]
	if item.ApprovalID == "" || item.Revision != 1 || item.ToolName != tool || item.Effect != "write" ||
		item.Policy != policy || item.CanApprove != (policy == "confirm") || item.ExpiresAt <= time.Now().Unix() ||
		len(item.ArgumentKeys) != 1 || item.ArgumentKeys[0] != "sku" {
		t.Fatal("incorrect approval details")
	}
	decision := path + "/approvals/" + item.ApprovalID
	const approve = `{"command_id":"decision","expected_revision":1,"decision":"approve"}`
	const reject = `{"command_id":"decision","expected_revision":1,"decision":"reject"}`
	status, failure := harness.Failed, ""
	var calls int32
	switch scenario {
	case "admin":
		request(token, decision, approve, 403)
		request(token, decision, reject, 403)
		status = harness.WaitingApproval
	case "expired":
		if err := db.Model(&ledger.Invocation{}).Where("step_id=?", item.ApprovalID).Update("expires_at", 0).Error; err != nil {
			t.Fatal(err)
		}
		if items := request(token, path, "", 200).Approvals; len(items) != 0 {
			t.Fatal("expired approval is still actionable")
		}
		request(token, decision, approve, 409)
		failure = "approval_expired"
	case "reject":
		if got := request(token, decision, reject, 200); got.Status != rt.Rejected || got.ApprovalID != item.ApprovalID || got.RunID != run.RunID {
			t.Fatal("incorrect rejection receipt")
		}
		request(token, decision, approve, 409)
		failure = "approval_rejected"
	case "revoked":
		request(token, decision, approve, 200)
		setApprovalScopes(t, db, &key, apikey.ScopeRun, apikey.ScopeRunsRead)
		request(token, decision, approve, 403)
		if _, err := worker(s, "revoked").Once(f.ctx); !errors.Is(err, harness.ErrDenied) {
			t.Fatal("MCP dispatched after losing approval permission", err)
		}
		failure = "access_denied"
	case "approve":
		w := httptest.NewRecorder()
		get := httptest.NewRequest(http.MethodGet, path+"/approvals", nil)
		get.Header.Set("Authorization", "Bearer "+token)
		router.ServeHTTP(w, get)
		if w.Code != http.StatusNotFound {
			t.Fatal("unexpected standalone approvals endpoint")
		}
		setApprovalScopes(t, db, &key, apikey.ScopeRunsRead, apikey.ScopeRunsApprove)
		if got := request(token, path, "", 200); got.Status != harness.WaitingApproval || len(got.Approvals) != 0 {
			t.Fatal("approval details exposed without the run permission")
		}
		request(token, decision, approve, 403)
		setApprovalScopes(t, db, &key, apikey.ScopeRun, apikey.ScopeRunsRead, apikey.ScopeRunsApprove)
		_, other := issueAPIKey(t, db, apikey.ScopeRun, apikey.ScopeRunsRead, apikey.ScopeRunsApprove)
		request(other, path, "", 404)
		request(other, decision, approve, 404)
		request(token, runs+"/1/approvals/"+item.ApprovalID, approve, 404)
		request(token, decision, strings.Replace(approve, ":1", ":2", 1), 409)
		request(token, decision, strings.Replace(approve, "approve", "allow", 1), 422)
		request(token, decision, strings.Replace(approve, "{", `{"remember":true,`, 1), 400)
		// Exercise the parent row lock on two connections in the PostgreSQL suite.
		if db.Dialector.Name() == "postgres" {
			pool, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			pool.SetMaxOpenConns(2)
			defer pool.SetMaxOpenConns(1)
		}
		var wg sync.WaitGroup
		for range 2 {
			wg.Go(func() {
				if got := request(token, decision, approve, 200); got.Status != rt.Approved || got.ApprovalID != item.ApprovalID || got.RunID != run.RunID {
					t.Error("incorrect approval receipt")
				}
			})
		}
		wg.Wait()
		request(token, decision, reject, 409)
		if items := request(token, path, "", 200).Approvals; len(items) != 0 || f.remote.Calls.Load() != 0 {
			t.Fatal("decision did not clear approval or dispatched early")
		}
		f.step(t, s)
		f.step(t, s)
		request(token, decision, approve, 200)
		status, calls = harness.Succeeded, 1
	}
	result := request(token, path, "", 200)
	if result.Status != status || result.ErrorCode != failure || result.RunID != run.RunID || result.ConversationID != run.ConversationID ||
		(status == harness.Succeeded && result.Answer != "done") || (status != harness.WaitingApproval && len(result.Approvals) != 0) ||
		f.remote.Calls.Load() != calls {
		t.Fatalf("unexpected run status %q, error %q, tool calls %d", result.Status, result.ErrorCode, f.remote.Calls.Load())
	}
}
