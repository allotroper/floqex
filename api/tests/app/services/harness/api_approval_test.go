package harness_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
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
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// A confirmation ends the HTTP exchange but not the run. Replaying the
// original request after approval must never send a second write.
func TestHarnessAPIApprovalHTTP(t *testing.T) {
	for _, mode := range []string{"sync", "stream", "async"} {
		t.Run(mode, func(t *testing.T) {
			db := database(t)
			testAPIApprovalHTTP(t, db, db, mode)
		})
	}
}

func testAPIApprovalHTTP(t *testing.T, db, workerDB *gorm.DB, mode string) {
	old := dbglobal.DB
	dbglobal.DB = db
	t.Cleanup(func() { dbglobal.DB = old })
	f := newTools(t, db)
	b := f.bindings["save_draft"]
	c := f.config
	c.Stream, c.Async = mode == "stream", mode == "async"
	c.RootRole.MCPBindings = []mcp.Binding{b}
	publish(t, db, owner, save(t, db, owner, c))
	key, token := issueAPIKey(t, db, apikey.ScopeRun, apikey.ScopeRunsRead)
	s := agentService(t, workerDB, func(req llm.Request) (llm.Turn, error) {
		if len(req.History) == 0 {
			return llm.Turn{Calls: []llm.Call{call("tool", rt.Alias(b), `{"sku":"private-value"}`)}}, nil
		}
		return llm.Turn{Text: "approved result"}, nil
	})
	router := gin.New()
	external.RegisterAgents(router.Group("/v1"))
	const path = "/v1/external/agents/30/runs"
	const body = `{"request_id":"first","query":"question"}`
	request := func(method, url, input string, code int, events ...string) harness.APIResult {
		t.Helper()
		ctx, cancel := context.WithTimeout(f.ctx, 5*time.Second)
		defer cancel()
		req := httptest.NewRequestWithContext(ctx, method, url, strings.NewReader(input))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("HTTP %d, want %d", w.Code, code)
		}
		raw := w.Body.String()
		if strings.Contains(raw, "private") || strings.Contains(raw, token) || strings.Contains(raw, "products.example") ||
			(!slices.Contains(key.Scopes, apikey.ScopeRunsApprove) &&
				(strings.Contains(raw, "approval_id") || strings.Contains(raw, "save_draft"))) {
			t.Fatal("internal tool data leaked")
		}
		if code >= 400 {
			return harness.APIResult{}
		}
		var reply struct {
			Type   string
			Status int
			Data   harness.APIResult
		}
		if len(events) == 0 {
			if json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.Status != 0 {
				t.Fatal("expected JSON response")
			}
		} else {
			var id, conversation string
			for _, line := range strings.Split(raw, "\n") {
				data, ok := strings.CutPrefix(line, "data: ")
				if !ok {
					continue
				}
				reply.Data = harness.APIResult{}
				if json.Unmarshal([]byte(data), &reply) != nil || len(events) == 0 || events[0] != reply.Type {
					t.Fatalf("unexpected event %q", reply.Type)
				}
				if reply.Type != "run.waiting_approval" && len(reply.Data.Approvals) != 0 {
					t.Fatal("approval details outside waiting event")
				}
				if reply.Type == "run.started" {
					id, conversation = reply.Data.RunID, reply.Data.ConversationID
				}
				events = events[1:]
			}
			if len(events) != 0 || reply.Data.RunID != id || reply.Data.ConversationID != conversation {
				t.Fatal("missing events or mismatched receipt")
			}
		}
		if reply.Data.RunID == "" || reply.Data.ConversationID == "" {
			t.Fatal("missing run or conversation ID")
		}
		if reply.Data.Status != harness.WaitingApproval && len(reply.Data.Approvals) != 0 {
			t.Fatal("approval details outside waiting receipt")
		}
		return reply.Data
	}

	// Explicitly drive async to the wait state before replaying.
	if c.Async {
		request(http.MethodPost, path, body, http.StatusAccepted)
		f.step(t, s)
	}
	ctx, cancel := context.WithCancel(f.ctx)
	done := make(chan error, 1)
	go func() { done <- worker(s, "http-approval").Serve(ctx, false) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	})
	waiting := func() harness.APIResult {
		t.Helper()
		if c.Stream {
			return request(http.MethodPost, path, body, http.StatusOK, "run.started", "run.waiting_approval")
		}
		return request(http.MethodPost, path, body, http.StatusAccepted)
	}
	receipt := waiting()
	if receipt.Status != harness.WaitingApproval || receipt.Answer != "" || receipt.ErrorCode != "" || len(receipt.Approvals) != 0 {
		t.Fatal("expected pending approval without a tool call or answer")
	}
	url := path + "/" + receipt.RunID
	if got := request(http.MethodGet, url, "", http.StatusOK); !reflect.DeepEqual(got, receipt) {
		t.Fatal("run query exposed extra details without approval rights")
	}
	// The original call and its idempotent replay can deliver the approval
	// without granting access to the separate history endpoint.
	setApprovalScopes(t, db, &key, apikey.ScopeRun, apikey.ScopeRunsApprove)
	pending := waiting()
	if pending.RunID != receipt.RunID || pending.ConversationID != receipt.ConversationID ||
		pending.Status != harness.WaitingApproval || len(pending.Approvals) != 1 || f.remote.Calls.Load() != 0 {
		t.Fatal("approval missing from the original run's waiting receipt")
	}
	item := pending.Approvals[0]
	if !item.CanApprove || item.ToolName != "save_draft" || item.Policy != "confirm" || item.ApprovalID == "" ||
		item.Revision < 1 || !slices.Equal(item.ArgumentKeys, []string{"sku"}) {
		t.Fatal("missing or unsafe tool approval details")
	}
	request(http.MethodGet, url, "", http.StatusForbidden)
	setApprovalScopes(t, db, &key, apikey.ScopeRun, apikey.ScopeRunsRead, apikey.ScopeRunsApprove)
	if got := request(http.MethodGet, url, "", http.StatusOK); !reflect.DeepEqual(got, pending) {
		t.Fatal("run query and waiting receipt disagree on approval details")
	}
	request(http.MethodPost, path, `{"query":"next","conversation_id":"`+pending.ConversationID+`"}`, http.StatusConflict)
	items, err := s.Approvals(f.ctx, "10", "20")
	if err != nil || len(items) != 1 || items[0].RunID != pending.RunID ||
		items[0].ID != item.ApprovalID || items[0].Revision != item.Revision {
		t.Fatal("missing confirmation", err)
	}
	if _, err := s.Decide(f.ctx, "10", "20", items[0].ID, harness.Decision{CommandID: "approve", ExpectedRevision: items[0].Revision, Decision: "approve"}); err != nil {
		t.Fatal(err)
	}
	var result harness.APIResult
	switch mode {
	case "stream":
		result = request(http.MethodPost, path, body, http.StatusOK, "run.started", "message.delta", "run.completed")
	case "sync":
		result = request(http.MethodPost, path, body, http.StatusOK)
	case "async":
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			result = request(http.MethodGet, url, "", http.StatusOK)
			if result.Status != harness.Queued && result.Status != harness.Running {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if result.Status != harness.Succeeded || result.Answer != "approved result" || result.RunID != pending.RunID || result.ConversationID != pending.ConversationID || f.remote.Calls.Load() != 1 {
		t.Fatalf("incorrect resume, status %q", result.Status)
	}
	count(t, db, &model.Run{}, 1)
}
