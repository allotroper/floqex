package harness_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/external"
	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/app/services/mcp"
	rt "github.com/allotroper/floqex/api/app/services/toolruntime"
	dbglobal "github.com/allotroper/floqex/api/library/database"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestHarnessAPIIncludeSteps(t *testing.T) {
	t.Run("delegated roles", testStepsDelegation)
	t.Run("workflow node IDs", testWorkflowNodeIDs)
	t.Run("protected model output", testProtectedSteps)
	for _, mode := range []string{"sync", "async", "sync-final", "stream", "stream-final", "reject"} {
		t.Run(mode, func(t *testing.T) {
			f := newTools(t, database(t))
			c := f.config
			c.Async = mode == "async"
			c.Stream = strings.HasPrefix(mode, "stream") || mode == "reject"
			c.IncludeSteps = new(!strings.HasSuffix(mode, "-final"))
			if c.Stream {
				c.RootRole.MCPBindings = []mcp.Binding{f.bindings["save_draft"]}
			}
			f.config = save(t, f.db, owner, c)
			publish(t, f.db, owner, f.config)
			client := newStepsClient(t, f.db, *c.IncludeSteps)
			if c.Stream {
				testStepsStream(t, f, client, mode == "reject")
			} else {
				testStepsJSON(t, f, client)
			}
			count(t, f.db, &model.Run{}, 1)
		})
	}
}

const (
	stepsQuestion = `{"request_id":"one","query":"internal-only query"}`
	stepsThinking = "核对中"
	stepsPrefix   = "第一段"
	stepsSuffix   = "第二段"
	stepsAnswer   = stepsPrefix + stepsSuffix
)

type stepsClient struct {
	server  *httptest.Server
	key     apikey.View
	token   string
	include bool
}

type stepsData struct {
	harness.APIResult
	Origin       string  `json:"origin"`
	Revision     int64   `json:"revision"`
	Position     *int    `json:"position"`
	Text         string  `json:"text"`
	NodeID       string  `json:"node_id"`
	RoleName     string  `json:"role_name"`
	IsMainRole   *bool   `json:"is_main_role"`
	Kind         string  `json:"kind"`
	IsRoleResult *bool   `json:"is_role_result"`
	Thinking     *string `json:"thinking"`
}

func newStepsClient(t *testing.T, db *gorm.DB, include bool) stepsClient {
	t.Helper()
	prior := dbglobal.DB
	dbglobal.DB = db
	t.Cleanup(func() { dbglobal.DB = prior })
	key, token := issueAPIKey(t, db, apikey.ScopeRun, apikey.ScopeRunsRead, apikey.ScopeRunsApprove)
	router := gin.New()
	external.RegisterAgents(router.Group("/v1"))
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return stepsClient{server, key, token, include}
}

func (c stepsClient) request(t *testing.T, suffix, body string, stream bool, status int) io.Reader {
	t.Helper()
	method, want := http.MethodGet, "application/json"
	if stream {
		want = "text/event-stream"
	}
	accept := want
	if !c.include {
		// An old client's opt-in header cannot override an explicit false.
		accept = "text/event-stream; progress=steps, application/json"
	}
	if body != "" {
		method = http.MethodPost
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, method, c.server.URL+"/v1/external/agents/30/runs"+suffix, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	response, err := c.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { response.Body.Close() })
	if response.StatusCode != status || !strings.HasPrefix(response.Header.Get("Content-Type"), want) || response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("HTTP %d, expected %d %s", response.StatusCode, status, want)
	}
	return response.Body
}

func (c stepsClient) check(t *testing.T, raw string) {
	t.Helper()
	if strings.Contains(raw, `"role_id":`) {
		t.Fatal("public step identifiers must use node_id")
	}
	for _, private := range []string{
		c.token, "private prompt", "internal-only", "private-receipt", "products.example",
		"encrypted_reasoning", "credential_fingerprint", "argument_salt", `"task_id"`, `"assignment"`, `"arguments"`, `"node_role_id"`, `"binding_id"`,
	} {
		if strings.Contains(raw, private) {
			t.Fatal("external response disclosed private run data")
		}
	}
	if !c.include && (strings.Contains(raw, `"steps":`) || strings.Contains(raw, `"node_id":`) || strings.Contains(raw, `"is_main_role":`) ||
		strings.Contains(raw, stepsThinking) || strings.Contains(raw, "准备调用")) {
		t.Fatal("result-only release exposed step details")
	}
}

func (c stepsClient) json(t *testing.T, suffix, body string, status int) stepsData {
	t.Helper()
	raw, err := io.ReadAll(c.request(t, suffix, body, false, status))
	if err != nil {
		t.Fatal(err)
	}
	c.check(t, string(raw))
	if status >= 400 {
		if strings.Contains(string(raw), `"run_id"`) || strings.Contains(string(raw), `"steps"`) {
			t.Fatal("unauthorized reader saw private run state")
		}
		return stepsData{}
	}
	var response struct {
		Status int
		Data   stepsData
	}
	if json.Unmarshal(raw, &response) != nil || response.Status != 0 || response.Data.RunID == "" {
		t.Fatal("malformed run result")
	}
	return response.Data
}

func testStepsJSON(t *testing.T, f *toolFixture, client stepsClient) {
	s, err := harness.NewStreamingAgentService(f.db, func(ctx context.Context, _ *gorm.DB, _ llm.Request, emit, think func(string) error) (llm.Turn, error) {
		if err := think(stepsThinking); err != nil {
			return llm.Turn{}, err
		}
		return llm.Turn{Text: stepsAnswer, EncryptedReasoning: []string{"internal-only"}}, emit(stepsAnswer)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !f.config.Async {
		ctx, stop := context.WithCancel(f.ctx)
		done := make(chan error, 1)
		go func() { done <- worker(s, "steps").Serve(ctx, false) }()
		t.Cleanup(func() {
			stop()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		})
	}
	checkResult := func(got stepsData) {
		t.Helper()
		if got.Status != harness.Succeeded || got.Answer != stepsAnswer || got.IncludeSteps == nil || *got.IncludeSteps != client.include {
			t.Fatal("missing final answer or incorrect release policy")
		}
		if client.include && (len(got.Steps) != 1 || got.Steps[0].Text != stepsAnswer || got.Steps[0].Thinking != stepsThinking ||
			got.Steps[0].NodeID != "root" || !got.Steps[0].IsMainRole || !got.Steps[0].IsRoleResult ||
			got.Steps[0].Status != harness.Succeeded || got.Steps[0].RoleName != f.config.RootRole.Name) {
			t.Fatal("missing committed model step")
		}
	}
	var first stepsData
	if f.config.Async {
		first = client.json(t, "", stepsQuestion, 202)
		if first.Answer != "" || first.Steps != nil || first.Status != harness.Queued {
			t.Fatal("an async submission must only acknowledge the run")
		}
		f.step(t, s)
		if replay := client.json(t, "", stepsQuestion, 202); replay.RunID != first.RunID || replay.Answer != "" || replay.Steps != nil {
			t.Fatal("async replay returned results through the submission endpoint")
		}
	} else {
		first = client.json(t, "", stepsQuestion, 200)
		checkResult(first)
	}
	// A new release cannot retroactively expose or suppress an old run's steps.
	f.config.IncludeSteps = new(!client.include)
	publish(t, f.db, owner, save(t, f.db, owner, f.config))
	path := "/" + first.RunID
	checkResult(client.json(t, path, "", 200))
	_, client.token = issueAPIKey(t, f.db, apikey.ScopeRunsRead)
	client.json(t, path, "", 404)
}

type stepsFrame struct {
	Type string
	ID   string `json:"run_id"`
	Data stepsData
}

type stepsReader struct {
	*bufio.Scanner
	completed map[int]stepsData
}

func (c stepsClient) stream(t *testing.T, path, body string) *stepsReader {
	t.Helper()
	return &stepsReader{bufio.NewScanner(c.request(t, path, body, true, 200)), make(map[int]stepsData)}
}

// Each snapshot is followed by exactly one result per newly committed position.
// Reconnects replay the same positions, even when an entire turn fit between ticks.
func (c stepsClient) next(t *testing.T, r *stepsReader, id string) stepsFrame {
	t.Helper()
	e := c.frame(t, r, id)
	if e.Type != "run.snapshot" {
		return e
	}
	for _, step := range e.Data.Steps {
		if step.Status != harness.Succeeded {
			continue
		}
		if _, seen := r.completed[step.Position]; seen {
			continue
		}
		result := c.frame(t, r, id)
		d := result.Data
		if result.Type != "step.completed" || d.Position == nil || *d.Position != step.Position ||
			d.NodeID != step.NodeID || d.RoleName != step.RoleName || d.Kind != step.Kind || d.Status != step.Status ||
			d.IsMainRole == nil || *d.IsMainRole != step.IsMainRole ||
			d.IsRoleResult == nil || *d.IsRoleResult != step.IsRoleResult || d.Text != step.Text || d.Thinking != nil {
			t.Fatalf("missing or inconsistent completion for position %d, received %q", step.Position, result.Type)
		}
		r.completed[step.Position] = d
	}
	return e
}

func (c stepsClient) frame(t *testing.T, r *stepsReader, id string) stepsFrame {
	t.Helper()
	var name string
	for r.Scan() {
		if r.Text() == "" {
			name = ""
			continue
		}
		if value, ok := strings.CutPrefix(r.Text(), "event:"); ok {
			name = strings.TrimPrefix(value, " ")
			continue
		}
		raw, ok := strings.CutPrefix(r.Text(), "data: ")
		if !ok {
			continue
		}
		c.check(t, raw)
		var e stepsFrame
		if json.Unmarshal([]byte(raw), &e) != nil || e.ID == "" || (id != "" && e.ID != id) {
			t.Fatal("invalid SSE frame or inconsistent top-level run ID")
		}
		if name == "" || name != e.Type {
			t.Fatalf("the SSE event name must match the JSON type %q", e.Type)
		}
		d := e.Data
		if e.Type == "run.snapshot" {
			if !c.include || d.Origin != model.OriginAPI || d.IncludeSteps == nil || !*d.IncludeSteps || d.Revision <= 0 || len(d.Steps) == 0 {
				t.Fatal("missing or unexpected API snapshot")
			}
			for i, step := range d.Steps {
				if step.Position != i || step.Status == "" || step.Kind == "" || step.RoleName == "" || step.NodeID == "" ||
					(step.IsRoleResult && (step.Status != harness.Succeeded || step.Kind != "agent.turn" || step.Text == "")) {
					t.Fatal("step metadata is incomplete or unordered")
				}
			}
		} else if d.Steps != nil {
			t.Fatal("only snapshots may carry full steps on SSE")
		}
		return e
	}
	t.Fatalf("stream ended before expected event: %v", r.Err())
	return stepsFrame{}
}

func (c stepsClient) checkDeltas(t *testing.T, r *stepsReader, id string, position int, nodeID, name, text string, main bool) {
	t.Helper()
	want := map[string]string{"step.thinking": stepsThinking, "step.delta": text}
	for len(want) > 0 {
		e := c.next(t, r, id)
		d := e.Data
		if d.Position == nil || *d.Position != position || d.Kind != "agent.turn" || d.NodeID != nodeID ||
			d.RoleName != name || d.IsMainRole == nil || *d.IsMainRole != main || d.Text == "" || d.Text != want[e.Type] {
			t.Fatalf("cannot identify the expected role and content from %q alone", e.Type)
		}
		delete(want, e.Type)
	}
}

func testWorkflowNodeIDs(t *testing.T) {
	db := database(t)
	config := workflowFixture(t, db)
	config.Stream, config.IncludeSteps = true, new(true)
	config.Workflows.Pre = []cfg.WorkflowBinding{bindWorkflow("internal-only-source", "reference", "60")}
	config.Workflows.Pre[0].PublicID = new("lookup")
	config.Workflows.Post = []cfg.WorkflowBinding{bindWorkflow("review", "review", "60")}
	config = save(t, db, owner, config)
	publish(t, db, owner, config)
	client := newStepsClient(t, db, true)
	s := agentService(t, db, func(llm.Request) (llm.Turn, error) {
		return llm.Turn{Text: stepsAnswer}, nil
	})
	r := client.stream(t, "", stepsQuestion)
	start := client.next(t, r, "")
	if start.Type != "run.started" {
		t.Fatal("missing run start")
	}
	for range 3 {
		runStep(t, worker(s, "workflow"))
	}
	for {
		e := client.next(t, r, start.ID)
		if e.Type == "run.snapshot" {
			continue
		}
		if e.Type != "run.completed" || e.Data.Answer != stepsAnswer || len(r.completed) != 3 {
			t.Fatal("workflow did not complete in the expected order")
		}
		break
	}
	config.Workflows.Pre[0].PublicID = new("changed")
	publish(t, db, owner, save(t, db, owner, config))
	history := client.json(t, "/"+start.ID, "", 200)
	if len(history.Steps) != 3 {
		t.Fatal("missing workflow steps in history")
	}
	for i, want := range []string{"lookup", "root", "review"} {
		d := r.completed[i]
		if d.NodeID != want || history.Steps[i].NodeID != want || d.RoleName != config.RootRole.Name ||
			!*d.IsMainRole || *d.IsRoleResult || d.Text != "" {
			t.Fatalf("public node mismatch or private content at position %d", i)
		}
	}
}

func testProtectedSteps(t *testing.T) {
	db := database(t)
	config := workflowFixture(t, db)
	config.Stream, config.IncludeSteps = true, new(true)
	config.Workflows.Post = append(config.Workflows.Post, bindWorkflow("gate", "review", "63"))
	publish(t, db, owner, save(t, db, owner, config))
	client := newStepsClient(t, db, true)
	s := agentService(t, db, func(llm.Request) (llm.Turn, error) {
		return llm.Turn{Text: "internal-only draft"}, nil
	})
	r := client.stream(t, "", stepsQuestion)
	start := client.next(t, r, "")
	if start.Type != "run.started" {
		t.Fatal("missing run start")
	}
	runStep(t, worker(s, "root"))
	runStep(t, worker(s, "review"))
	for {
		e := client.next(t, r, start.ID)
		if e.Type == "run.snapshot" {
			continue
		}
		draft := r.completed[0]
		if e.Type != "run.failed" || e.Data.Answer != "" || draft.Kind != "agent.turn" || draft.Text != "" ||
			draft.IsRoleResult == nil || *draft.IsRoleResult {
			t.Fatal("a rejected model turn cannot be delivered as a role result")
		}
		break
	}
}

func testStepsDelegation(t *testing.T) {
	db := database(t)
	config := team(setupTeam(t, db))
	config.Stream, config.IncludeSteps, config.RootRole.AllowTemporary = true, new(true), true
	config.Roles[0].PublicID = new("audit_1")
	config = save(t, db, owner, config)
	publish(t, db, owner, config)
	client := newStepsClient(t, db, true)
	begin, finish := make(chan struct{}), make(chan struct{})
	s, err := harness.NewStreamingAgentService(db, func(ctx context.Context, _ *gorm.DB, req llm.Request, emit, think func(string) error) (llm.Turn, error) {
		switch req.System {
		case "internal-only temp":
			return llm.Turn{Text: "复查完成"}, nil
		case "sub":
			if req.Query == "internal-only B" {
				return llm.Turn{Text: "评审乙"}, nil
			}
			select {
			case <-ctx.Done():
				return llm.Turn{}, ctx.Err()
			case <-begin:
			}
			if err := think(stepsThinking); err != nil {
				return llm.Turn{}, err
			}
			if err := emit("评审甲"); err != nil {
				return llm.Turn{}, err
			}
			select {
			case <-ctx.Done():
				return llm.Turn{}, ctx.Err()
			case <-finish:
				return llm.Turn{Text: "评审甲"}, nil
			}
		}
		if len(req.History) == 0 {
			return llm.Turn{Text: "正在分配", Calls: []llm.Call{
				delegate("a", "reviewer", "internal-only A"),
				delegate("b", "reviewer", "internal-only B"),
				call("c", "create_assistant", `{"name":"复查员","prompt":"internal-only temp","task":"internal-only C"}`),
			}}, nil
		}
		return llm.Turn{Text: stepsAnswer}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	r := client.stream(t, "", stepsQuestion)
	start := client.next(t, r, "")
	if start.Type != "run.started" {
		t.Fatal("missing run start")
	}
	runStep(t, worker(s, "root"))
	done := startTurn(t, s)
	for {
		e := client.next(t, r, start.ID)
		if e.Type != "run.snapshot" || e.Data.Status == harness.Failed {
			t.Fatal("delegation failed")
		}
		if len(e.Data.Steps) == 4 && e.Data.Steps[1].Status == harness.Running {
			break
		}
	}
	close(begin)
	client.checkDeltas(t, r, start.ID, 1, "audit_1", config.Roles[0].Name, "评审甲", false)
	// A second invocation of the same role completes before the first one.
	// Its result must be readable without waiting for the team to finish.
	runStep(t, worker(s, "second"))
	for r.completed[2].Position == nil {
		e := client.next(t, r, start.ID)
		if e.Type != "run.snapshot" || e.Data.Answer != "" || r.completed[1].Position != nil {
			t.Fatal("unexpected completion while the first reviewer was still running")
		}
	}
	close(finish)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		runStep(t, worker(s, "remaining"))
	}
	for {
		e := client.next(t, r, start.ID)
		if e.Type == "run.snapshot" {
			continue
		}
		if e.Type != "run.completed" || e.Data.Answer != stepsAnswer || len(r.completed) != 5 {
			t.Fatal("expected distinct completions followed by the final answer")
		}
		break
	}
	// Republish the child's name and ID. A historical read must still agree with every
	// live completion, including both invocations of the same child.
	config.Roles[0].Name, config.Roles[0].PublicID = "复审员", new("next_reviewer")
	publish(t, db, owner, save(t, db, owner, config))
	history := client.json(t, "/"+start.ID, "", 200)
	if len(history.Steps) != len(r.completed) {
		t.Fatal("the query lost steps from the original run")
	}
	for i, want := range []struct {
		role, text  string
		main, final bool
	}{
		{"root", "正在分配", true, false},
		{"audit_1", "评审甲", false, true},
		{"audit_1", "评审乙", false, true},
		{"temp:3", "复查完成", false, true},
		{"root", stepsAnswer, true, true},
	} {
		d := r.completed[i]
		if d.NodeID != want.role || *d.IsMainRole != want.main || *d.IsRoleResult != want.final || d.Text != want.text {
			t.Fatalf("incorrect role or finality at position %d", i)
		}
		if step := history.Steps[i]; step.NodeID != want.role || step.RoleName != d.RoleName ||
			step.IsMainRole != want.main || step.IsRoleResult != want.final {
			t.Fatalf("republishing changed role identity at position %d", i)
		}
	}
}

func testStepsStream(t *testing.T, f *toolFixture, client stepsClient, reject bool) {
	begin, finish := make(chan struct{}), make(chan struct{})
	s, err := harness.NewStreamingAgentService(f.db, func(ctx context.Context, _ *gorm.DB, req llm.Request, emit, think func(string) error) (llm.Turn, error) {
		if len(req.History) == 0 {
			action := call("internal-only", rt.Alias(f.bindings["save_draft"]), `{"sku":"internal-only argument"}`)
			action.Signature = "internal-only signature"
			return llm.Turn{Text: "准备调用", Calls: []llm.Call{action}}, nil
		}
		select {
		case <-ctx.Done():
			return llm.Turn{}, ctx.Err()
		case <-begin:
		}
		if err := think(stepsThinking); err != nil {
			return llm.Turn{}, err
		}
		if err := emit(stepsPrefix); err != nil {
			return llm.Turn{}, err
		}
		select {
		case <-ctx.Done():
			return llm.Turn{}, ctx.Err()
		case <-finish:
			return llm.Turn{Text: stepsAnswer}, emit(stepsSuffix)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	var id, conversation string
	connect := func(path, body string) *stepsReader {
		t.Helper()
		r := client.stream(t, path, body)
		start := client.next(t, r, id)
		if id == "" {
			id, conversation = start.ID, start.Data.ConversationID
			checkConversationID(t, conversation)
		}
		if start.Type != "run.started" || start.Data.RunID != id || start.Data.ConversationID != conversation ||
			start.Data.IncludeSteps == nil || *start.Data.IncludeSteps != client.include {
			t.Fatal("stream did not preserve run, conversation and release policy")
		}
		return r
	}
	snapshot := func(r *stepsReader) stepsData {
		t.Helper()
		e := client.next(t, r, id)
		if e.Type != "run.snapshot" || e.Data.RunID != id || e.Data.ConversationID != conversation {
			t.Fatalf("expected snapshot, got %q", e.Type)
		}
		return e.Data
	}
	terminal := func(r *stepsReader, event, status string) stepsData {
		t.Helper()
		last := ""
		var text string
		for {
			e := client.next(t, r, id)
			switch e.Type {
			case "run.snapshot":
				if e.Data.RunID != id || e.Data.ConversationID != conversation {
					t.Fatal("snapshot changed identity")
				}
				last = e.Data.Status
				if last == harness.Succeeded && (len(e.Data.Steps) != 3 || e.Data.Steps[2].Text != stepsAnswer || e.Data.Steps[2].Thinking != stepsThinking) {
					t.Fatal("final snapshot did not contain the committed step")
				}
			case "message.delta":
				if client.include || event != "run.completed" {
					t.Fatal("answer delta would duplicate step text")
				}
				text += e.Data.Text
			case "step.delta":
				// The final fragment may flush before the worker commits the answer.
				if !client.include || event != "run.completed" || e.Data.Position == nil || *e.Data.Position != 2 || e.Data.Text != stepsSuffix {
					t.Fatal("unexpected final step fragment")
				}
			case event:
				if e.Data.RunID != id || e.Data.ConversationID != conversation || e.Data.Status != status ||
					(client.include && last != status) || (text != "" && text != e.Data.Answer) {
					t.Fatal("terminal event disagrees with the preceding stream")
				}
				for r.Scan() {
					if r.Text() != "" {
						t.Fatal("extra frame after terminal event")
					}
				}
				if r.Err() != nil {
					t.Fatal(r.Err())
				}
				return e.Data
			default:
				t.Fatalf("unexpected event %q before %s", e.Type, event)
			}
		}
	}

	live := connect("", stepsQuestion)
	f.step(t, s)
	wait := terminal(live, "run.waiting_approval", harness.WaitingApproval)
	if len(wait.Approvals) != 1 || f.remote.Calls.Load() != 0 {
		t.Fatal("expected a pending tool without dispatch")
	}
	f.config.IncludeSteps = new(!client.include)
	publish(t, f.db, owner, save(t, f.db, owner, f.config))
	path := "/" + id
	decision := path + "/approvals/" + wait.Approvals[0].ApprovalID
	if reject {
		client.json(t, decision, `{"command_id":"no","decision":"reject","expected_revision":1}`, 200)
		failed := terminal(connect(path, ""), "run.failed", harness.Failed)
		if failed.ErrorCode != "approval_rejected" || f.remote.Calls.Load() != 0 {
			t.Fatal("rejected tool was dispatched or lost its error code")
		}
		return
	}
	live = connect(decision, `{"command_id":"yes","decision":"approve","expected_revision":1}`)
	f.step(t, s)
	done := startTurn(t, s)
	var observer *stepsReader
	if client.include {
		for {
			state := snapshot(live)
			if len(state.Steps) == 3 && state.Steps[2].Status == harness.Running {
				if state.Steps[0].Text != "准备调用" || state.Steps[1].Kind != "mcp.call" || state.Steps[1].Status != harness.Succeeded {
					t.Fatal("resumed run lost the initial turn or the MCP step")
				}
				break
			}
		}
		// The active POST keeps runs:approve. The GET must stop before
		// sending any new preview after it loses runs:read.
		observer = connect(path, "")
		snapshot(observer)
		setApprovalScopes(t, f.db, &client.key, apikey.ScopeRun, apikey.ScopeRunsApprove)
	}
	// Do not allow the model to finish until its real-time output is visible.
	close(begin)
	if client.include {
		if event := client.next(t, observer, id); event.Type != "run.failed" || event.Data.Status != harness.Failed || event.Data.Answer != "" {
			t.Fatal("revoked reader received a step update")
		}
		setApprovalScopes(t, f.db, &client.key, apikey.ScopeRun, apikey.ScopeRunsRead, apikey.ScopeRunsApprove)
		client.checkDeltas(t, live, id, 2, "root", "主智能体", stepsPrefix, true)
	}
	again := connect(path, "")
	if client.include {
		if state := snapshot(again); len(state.Steps) != 3 || state.Steps[2].Thinking != stepsThinking || state.Steps[2].Text != stepsPrefix || state.Answer != "" {
			t.Fatal("reconnecting lost the in-flight preview or returned a premature answer")
		}
	}
	close(finish)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for _, r := range []*stepsReader{live, again} {
		if result := terminal(r, "run.completed", harness.Succeeded); result.Answer != stepsAnswer {
			t.Fatal("missing committed answer")
		}
		if client.include && (len(r.completed) != 3 || *r.completed[0].IsRoleResult || *r.completed[1].IsRoleResult ||
			r.completed[1].Text != "" || !*r.completed[2].IsRoleResult) {
			t.Fatal("intermediate turn, tool receipt and role result must stay distinct on resume")
		}
		for _, step := range r.completed {
			if step.NodeID != "root" || step.RoleName != "主智能体" || !*step.IsMainRole {
				t.Fatal("approval or reconnect changed the original role")
			}
		}
	}
	if f.remote.Calls.Load() != 1 {
		t.Fatal("renewing an SSE reader dispatched a tool twice")
	}
}
