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
	"github.com/gin-gonic/gin"
)

func TestHarnessAPIApprovalStream(t *testing.T) {
	for _, scenario := range []string{"approve", "query", "disconnect", "revoke-read", "reject", "sync", "async", "failure"} {
		t.Run(scenario, func(t *testing.T) { testApprovalStream(t, scenario) })
	}
}

type approvalFirstFlush struct {
	*httptest.ResponseRecorder
	first func()
}

func (w *approvalFirstFlush) Flush() {
	w.ResponseRecorder.Flush()
	if w.first != nil {
		w.first()
		w.first = nil
	}
}

// A resumed response starts with the original identity. Only a completed run
// may send text, and all of the text must match the committed answer.
func approvalFrames(t *testing.T, w *httptest.ResponseRecorder, terminal string) harness.APIResult {
	t.Helper()
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") || !w.Flushed {
		t.Fatal("expected a flushed event stream")
	}
	events := []string{"run.started", terminal}
	if terminal == "run.completed" {
		events = []string{"run.started", "message.delta", terminal}
	}
	var start, last harness.APIResult
	var text string
	for _, line := range strings.Split(w.Body.String(), "\n") {
		raw, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		var frame struct {
			Type string
			Data struct {
				harness.APIResult
				Text string
			}
		}
		if json.Unmarshal([]byte(raw), &frame) != nil || len(events) == 0 || frame.Type != events[0] {
			t.Fatalf("unexpected event %q", frame.Type)
		}
		events = events[1:]
		if frame.Type != "run.waiting_approval" && len(frame.Data.Approvals) > 0 {
			t.Fatal("unexpected approval details")
		}
		switch frame.Type {
		case "run.started":
			start = frame.Data.APIResult
			checkConversationID(t, start.ConversationID)
		case "message.delta":
			text = frame.Data.Text
		default:
			last = frame.Data.APIResult
		}
	}
	if len(events) > 0 || start.RunID == "" || start.RunID != last.RunID || start.ConversationID != last.ConversationID ||
		text != last.Answer || (terminal == "run.completed" && (last.Status != harness.Succeeded || text != "finished")) {
		t.Fatal("incomplete stream or mismatched run, conversation or answer")
	}
	return last
}

func testApprovalStream(t *testing.T, scenario string) {
	db := database(t)
	old := dbglobal.DB
	dbglobal.DB = db
	t.Cleanup(func() { dbglobal.DB = old })
	var f *toolFixture
	var binding mcp.Binding
	var calls atomic.Int32
	callCount := &calls
	if scenario == "failure" {
		if err := db.Exec("UPDATE workspace_has_users SET role='owner' WHERE user_id=20").Error; err != nil {
			t.Fatal(err)
		}
		f = &toolFixture{config: setupTeam(t, db)}
		f.ctx, binding = failingMCP(t, db, "stream", callCount)
	} else {
		f = newTools(t, db)
		binding, callCount = f.bindings["save_draft"], &f.remote.Calls
	}
	release := make(chan struct{})
	if scenario == "disconnect" || scenario == "revoke-read" {
		f.remote.Dispatch = func(ctx context.Context, _, _ string) (string, error) {
			select {
			case <-release:
				return "private-receipt", nil
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
	}
	c := f.config
	c.Stream, c.Async = scenario != "sync" && scenario != "async", scenario == "async"
	c.RootRole.MCPBindings = []mcp.Binding{binding}
	c = save(t, db, owner, c)
	publish(t, db, owner, c)
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		if len(req.History) == 0 || scenario == "approve" && len(req.History) == 1 {
			id := fmt.Sprintf("call-%d", len(req.History))
			return llm.Turn{Text: "private-plan", Calls: []llm.Call{call(id, rt.Alias(binding), `{"sku":"private-value"}`)}}, nil
		}
		return llm.Turn{Text: "finished"}, nil
	})
	key, token := issueAPIKey(t, db, apikey.ScopeRun, apikey.ScopeRunsApprove)
	work, stop := context.WithCancel(f.ctx)
	done := make(chan error, 1)
	go func() { done <- worker(s, "approval-stream").Serve(work, false) }()
	t.Cleanup(func() {
		stop()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Error("worker", err)
		}
	})

	const runs, stream = "/v1/external/agents/30/runs", "text/event-stream"
	const approve = `{"command_id":"approve-1","expected_revision":1,"decision":"approve"}`
	router := gin.New()
	external.RegisterAgents(router.Group("/v1"))
	var original harness.APIResult
	request := func(secret, path, body, accept string, status int, terminal string) harness.APIResult {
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
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		raw := w.Body.String()
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(raw, secret) ||
			strings.Contains(raw, "private-") || strings.Contains(raw, "products.example") {
			t.Fatalf("incorrect or unsafe response, HTTP %d, want %d", w.Code, status)
		}
		if terminal != "" {
			result := approvalFrames(t, w, terminal)
			if original.RunID != "" && (result.RunID != original.RunID || result.ConversationID != original.ConversationID) {
				t.Fatal("resuming created a different run or conversation")
			}
			return result
		}
		if !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Fatal("expected JSON response")
		}
		if status >= 400 {
			if strings.Contains(raw, original.RunID) || strings.Contains(raw, "finished") || strings.Contains(raw, "approval_id") {
				t.Fatal("denied request exposed private state")
			}
			return harness.APIResult{}
		}
		var reply struct {
			Status int
			Data   harness.APIResult
		}
		if json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.Status != 0 || reply.Data.RunID == "" ||
			(original.RunID != "" && reply.Data.RunID != original.RunID) {
			t.Fatal("invalid JSON receipt")
		}
		return reply.Data
	}

	// No request_id. The client must be able to finish using just the IDs
	// in the first terminal event, without resubmitting the original query.
	const question = `{"query":"private-question"}`
	if c.Stream {
		original = request(token, runs, question, "", 200, "run.waiting_approval")
	} else {
		original = request(token, runs, question, "", 202, "")
	}
	path := runs + "/" + original.RunID
	waitJSON := func() harness.APIResult {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			got := request(token, path, "", stream, 200, "")
			if got.Status != harness.Queued && got.Status != harness.Running {
				return got
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("non-streaming run did not settle")
		return harness.APIResult{}
	}
	if !c.Stream {
		setApprovalScopes(t, db, &key, apikey.ScopeRun, apikey.ScopeRunsApprove, apikey.ScopeRunsRead)
		if c.Async {
			original = waitJSON()
		}
	}
	if original.Status != harness.WaitingApproval || len(original.Approvals) != 1 || callCount.Load() != 0 {
		t.Fatal("expected one pending confirmation")
	}
	decision := path + "/approvals/" + original.Approvals[0].ApprovalID
	wantCalls := int32(1)
	switch scenario {
	case "approve":
		wantCalls = 2
		_, other := issueAPIKey(t, db, apikey.ScopeRun, apikey.ScopeRunsRead, apikey.ScopeRunsApprove)
		request(other, path, "", stream, 404, "")
		request(other, decision, approve, stream, 404, "")
		request(token, path, "", stream, 403, "")
		// Republish as non-streaming. The original run's snapshot must win.
		c.Stream = false
		publish(t, db, owner, save(t, db, owner, c))
		next := request(token, decision, approve, "text/event-stream, application/json", 200, "run.waiting_approval")
		if next.Status != harness.WaitingApproval || len(next.Approvals) != 1 ||
			next.Approvals[0].ApprovalID == original.Approvals[0].ApprovalID || callCount.Load() != 1 {
			t.Fatal("missing second approval")
		}
		second := path + "/approvals/" + next.Approvals[0].ApprovalID
		body := strings.Replace(approve, "approve-1", "approve-2", 1)
		request(token, second, body, stream, 200, "run.completed")
		request(token, second, body, stream, 200, "run.completed")
		request(token, second, strings.Replace(body, "approve-2", "new-command", 1), stream, 409, "")
		setApprovalScopes(t, db, &key, apikey.ScopeRunsRead)
		request(token, second, body, stream, 403, "")
		request(token, path, "", stream, 200, "run.completed")
	case "query":
		setApprovalScopes(t, db, &key, apikey.ScopeRunsRead)
		if got := request(token, path, "", stream, 200, "run.waiting_approval"); len(got.Approvals) != 0 {
			t.Fatal("read-only key received approval details")
		}
		setApprovalScopes(t, db, &key, apikey.ScopeRun, apikey.ScopeRunsApprove, apikey.ScopeRunsRead)
		if got := request(token, decision, approve, "", 200, ""); got.Status != rt.Approved {
			t.Fatal("missing JSON approval receipt")
		}
		request(token, path, "", stream, 200, "run.completed")
		for _, accept := range []string{"", "*/*", "text/event-stream;q=0, application/json"} {
			if got := request(token, path, "", accept, 200, ""); got.Status != harness.Succeeded || got.Answer != "finished" {
				t.Fatal("JSON result unavailable after streaming")
			}
		}
	case "disconnect", "revoke-read":
		// Pause tool dispatch until the HTTP reader is gone or no longer
		// authorized. Neither case may cancel or resubmit the original job.
		setApprovalScopes(t, db, &key, apikey.ScopeRun, apikey.ScopeRunsApprove, apikey.ScopeRunsRead)
		ctx, cancel := context.WithTimeout(f.ctx, 5*time.Second)
		defer cancel()
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, decision, strings.NewReader(approve))
		w := &approvalFirstFlush{httptest.NewRecorder(), cancel}
		if scenario == "revoke-read" {
			request(token, decision, approve, "", 200, "")
			req = httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
			w.first = func() {
				setApprovalScopes(t, db, &key, apikey.ScopeRun, apikey.ScopeRunsApprove)
				close(release)
			}
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", stream)
		router.ServeHTTP(w, req)
		raw := w.Body.String()
		if !strings.Contains(raw, "run.started") || !strings.Contains(raw, original.RunID) ||
			strings.Contains(raw, "private-") || strings.Contains(raw, "finished") || strings.Contains(raw, "message.delta") {
			t.Fatal("missing first frame or leaked result after disconnect or revocation")
		}
		if scenario == "disconnect" {
			close(release)
			if !errors.Is(ctx.Err(), context.Canceled) || strings.Count(raw, "data: ") != 1 {
				t.Fatal("expected immediate disconnect after run.started")
			}
			request(token, path, "", stream, 200, "run.completed")
		} else {
			if !strings.Contains(raw, "run.failed") || strings.Contains(raw, "run.completed") {
				t.Fatal("read stream continued after permission revocation")
			}
			request(token, path, "", stream, 403, "")
		}
		request(token, decision, approve, stream, 200, "run.completed")
	case "reject":
		wantCalls = 0
		if got := request(token, decision, strings.Replace(approve, `"approve"`, `"reject"`, 1), stream, 200, ""); got.Status != rt.Rejected {
			t.Fatal("missing rejection receipt")
		}
		setApprovalScopes(t, db, &key, apikey.ScopeRunsRead)
		if got := request(token, path, "", stream, 200, "run.failed"); got.Status != harness.Failed || got.ErrorCode != "approval_rejected" {
			t.Fatal("reconnecting after rejection lost the terminal reason")
		}
	case "sync", "async":
		if got := request(token, decision, approve, stream, 200, ""); got.Status != rt.Approved {
			t.Fatal("non-streaming run changed response mode")
		}
		if got := waitJSON(); got.Status != harness.Succeeded || got.Answer != "finished" {
			t.Fatal("non-streaming run did not return the final answer")
		}
	case "failure":
		failed := request(token, decision, approve, stream, 200, "run.failed")
		if failed.Status != harness.Failed || failed.ErrorCode != "mcp_error" ||
			failed.APIMCPError == nil || failed.Message != "搜索配额已用完" || failed.ToolName != "lookup" {
			t.Fatal("missing upstream error in resumed stream")
		}
	}
	if callCount.Load() != wantCalls {
		t.Fatalf("tool dispatched %d times, want %d", callCount.Load(), wantCalls)
	}
	count(t, db, &model.Run{}, 1)
}
