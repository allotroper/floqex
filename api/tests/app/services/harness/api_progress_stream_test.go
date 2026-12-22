package harness_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/external"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/harness"
	"github.com/allotroper/floqex/api/app/services/mcp"
	rt "github.com/allotroper/floqex/api/app/services/toolruntime"
	dbglobal "github.com/allotroper/floqex/api/library/database"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestHarnessAPIProgressStream(t *testing.T) {
	t.Run("MCP progress and concurrent readers", func(t *testing.T) { testProgressStream(t, true) })
	t.Run("live answer", func(t *testing.T) { testProgressStream(t, false) })
}

func testProgressStream(t *testing.T, withTool bool) {
	db := database(t)
	old := dbglobal.DB
	dbglobal.DB = db
	t.Cleanup(func() { dbglobal.DB = old })
	f := newTools(t, db)
	c := f.config
	c.Stream = true
	binding := f.bindings["lookup"]
	toolRelease, answerRelease := make(chan struct{}), make(chan struct{})
	answerReady := make(chan struct{})
	if withTool {
		c.RootRole.MCPBindings = []mcp.Binding{binding}
		f.remote.Dispatch = func(ctx context.Context, _, _ string) (string, error) {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-toolRelease:
				return "internal-only receipt", nil
			}
		}
	}
	publish(t, db, owner, save(t, db, owner, c))
	key, token := issueAPIKey(t, db, apikey.ScopeRun, apikey.ScopeRunsRead)
	const prefix, suffix = "第一段", "第二段"
	s, err := harness.NewStreamingAgentService(db, func(ctx context.Context, _ *gorm.DB, req llm.Request, emit, think func(string) error) (llm.Turn, error) {
		if err := think("internal-only reasoning"); err != nil {
			return llm.Turn{}, err
		}
		if withTool && len(req.History) == 0 {
			const plan = "internal-only plan"
			action := call("internal-only", rt.Alias(binding), `{"sku":"internal-only argument"}`)
			return llm.Turn{Text: plan, Calls: []llm.Call{action}}, emit(plan)
		}
		const first = "<think>internal-only thought</think>" + prefix
		if err := emit(first); err != nil {
			return llm.Turn{}, err
		}
		select {
		case <-ctx.Done():
			return llm.Turn{}, ctx.Err()
		case answerReady <- struct{}{}:
		}
		select {
		case <-ctx.Done():
			return llm.Turn{}, ctx.Err()
		case <-answerRelease:
			return llm.Turn{Text: first + suffix}, emit(suffix)
		}
	})
	if err != nil {
		t.Fatal(err)
	}

	const path = "/v1/external/agents/30/runs"
	const accept = "text/event-stream; progress=steps, application/json"
	router := gin.New()
	external.RegisterAgents(router.Group("/v1"))
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	var original harness.APIResult
	connect := func(method, url, header, body string) *bufio.Scanner {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, server.URL+url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Accept", header)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
			t.Fatalf("expected a live event stream, got HTTP %d", resp.StatusCode)
		}
		reader := bufio.NewScanner(resp.Body)
		var start harness.APIResult
		nextFrame(t, reader, "", "run.started", &start)
		if original.RunID == "" {
			checkConversationID(t, start.ConversationID)
			original = start
		}
		if start.RunID == "" || start.RunID != original.RunID || start.ConversationID != original.ConversationID {
			t.Fatal("stream changed identity")
		}
		return reader
	}
	progress := func(reader *bufio.Scanner, steps int) {
		t.Helper()
		var data map[string]json.RawMessage
		nextFrame(t, reader, "", "run.progress", &data)
		if len(data) != 2 || string(data["run_id"]) != `"`+original.RunID+`"` || string(data["completed_steps"]) != strconv.Itoa(steps) {
			t.Fatal("progress must contain only the run ID and completed step count")
		}
	}
	delta := func(reader *bufio.Scanner, want string) {
		t.Helper()
		var data struct{ Text string }
		nextFrame(t, reader, "", "message.delta", &data)
		if data.Text != want {
			t.Fatal("unexpected answer fragment")
		}
	}
	end := func(reader *bufio.Scanner) {
		t.Helper()
		for reader.Scan() {
			if reader.Text() != "" {
				t.Fatal("unexpected data after completion")
			}
		}
		if err := reader.Err(); err != nil {
			t.Fatal(err)
		}
	}

	// Attach real HTTP readers before executing any steps. A buffered response
	// or a reader that only replays the terminal event cannot unlock the worker.
	live := connect(http.MethodPost, path, accept, `{"query":"internal-only question"}`)
	url := path + "/" + original.RunID
	var revoked *bufio.Scanner
	if withTool {
		revoked = connect(http.MethodGet, url, accept, "")
	}
	work, stop := context.WithCancel(f.ctx)
	done := make(chan error, 1)
	go func() { done <- worker(s, "api-progress").Serve(work, false) }()
	t.Cleanup(func() {
		stop()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Error("worker", err)
		}
	})
	if withTool {
		progress(live, 1)
		progress(revoked, 1)
		// Keep the POST authorized but revoke the GET before the next step.
		setApprovalScopes(t, db, &key, apikey.ScopeRun)
		close(toolRelease)
	}
	select {
	case <-ctx.Done():
		t.Fatal("worker did not reach the final model turn")
	case <-answerReady:
	}
	readers := []*bufio.Scanner{live}
	want := suffix
	if withTool {
		progress(live, 2)
		var failed harness.APIResult
		nextFrame(t, revoked, "", "run.failed", &failed)
		if failed.RunID != original.RunID || failed.Status != harness.Failed || failed.Answer != "" {
			t.Fatal("revoked reader still has access to this run")
		}
		end(revoked)
		setApprovalScopes(t, db, &key, apikey.ScopeRun, apikey.ScopeRunsRead)
		// A new subscription sees the current count, without replaying step 1.
		resumed := connect(http.MethodGet, url, accept, "")
		progress(resumed, 2)
		// The same live run must keep the original event sequence for clients
		// that did not request progress.
		readers = append(readers, resumed,
			connect(http.MethodGet, url, "text/event-stream, application/json", ""),
			connect(http.MethodGet, url, "text/event-stream; progress=steps; q=0, text/event-stream", ""))
		want = prefix + suffix
	} else {
		delta(live, prefix)
	}
	close(answerRelease)
	for _, reader := range readers {
		delta(reader, want)
		var result harness.APIResult
		nextFrame(t, reader, "", "run.completed", &result)
		if result.RunID != original.RunID || result.ConversationID != original.ConversationID ||
			result.Status != harness.Succeeded || result.Answer != prefix+suffix {
			t.Fatal("incorrect or incomplete final response")
		}
		end(reader)
	}
	if withTool && f.remote.Calls.Load() != 1 {
		t.Fatal("attaching a reader must not duplicate the tool invocation")
	}
}
