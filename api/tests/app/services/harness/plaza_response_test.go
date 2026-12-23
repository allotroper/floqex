package harness_test

import (
	"bufio"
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
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/app/services/plaza"
	dbglobal "github.com/allotroper/floqex/api/library/database"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestPlazaResponsePolicy(t *testing.T) {
	for _, tc := range []struct {
		name         string
		steps, async bool
	}{
		{"sync", true, false}, {"async", true, true}, {"sync-final", false, false}, {"async-final", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) { testPlazaJSON(t, tc.steps, tc.async) })
	}
	t.Run("step-events", func(t *testing.T) { testPlazaStream(t, database(t), true) })
	t.Run("referenced role IDs", testPlazaReferencedRoleIDs)
	t.Run("answer-events", func(t *testing.T) { testPlazaStream(t, database(t), false) })
	for _, stream := range []bool{true, false} {
		name := "nonstream-approval"
		if stream {
			name = "private-stream-approval"
		}
		t.Run(name, func(t *testing.T) {
			f := newTools(t, database(t))
			f.config.Stream, f.config.IncludeSteps = stream, new(!stream)
			_, v := f.start(t, "save_draft")
			if len(v.Steps) != 1 || v.Steps[0].Position != 1 || v.Steps[0].Assignment != "" || v.Steps[0].Text != "" ||
				v.Steps[0].ToolView == nil || !v.Steps[0].CanApprove || v.Status != harness.WaitingApproval {
				t.Fatal("must project only the pending tool, without the model turn")
			}
			if stream {
				r := bufio.NewScanner(streamEndpoint(t, f.db, v.RunID)(member.UserID).Body)
				nextNamedFrame(t, r, v.RunID, "run.started", &harness.RunView{})
				var waiting harness.RunView
				nextNamedFrame(t, r, v.RunID, "run.waiting_approval", &waiting)
				if len(waiting.Steps) != 1 || !waiting.Steps[0].CanApprove {
					t.Fatal("missing approval")
				}
			}
		})
	}
}

func nextNamedFrame(t *testing.T, r *bufio.Scanner, id, kind string, dst any) {
	t.Helper()
	for r.Scan() {
		if r.Text() == "" || strings.HasPrefix(r.Text(), ":") {
			continue
		}
		if r.Text() != "event: "+kind {
			t.Fatalf("missing SSE event name %q", kind)
		}
		nextFrame(t, r, id, kind, dst)
		return
	}
	t.Fatalf("stream ended before %q: %v", kind, r.Err())
}

func testPlazaStream(t *testing.T, db *gorm.DB, details bool) {
	c := setupTeam(t, db)
	c.Stream, c.IncludeSteps = true, new(details)
	c = save(t, db, owner, c)
	publish(t, db, owner, c)
	begin, resume := make(chan struct{}), make(chan struct{})
	s, err := harness.NewStreamingAgentService(db, func(ctx context.Context, _ *gorm.DB, _ llm.Request, emit, think func(string) error) (llm.Turn, error) {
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
		case <-resume:
		}
		return llm.Turn{Text: stepsAnswer}, emit(stepsSuffix)
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.SubmitAgent(t.Context(), member, model.OriginPlaza, harness.Submission{RequestID: "one", Query: "hello"})
	if err != nil || !v.Stream || v.IncludeSteps == nil || *v.IncludeSteps != details || (len(v.Steps) > 0) != details {
		t.Fatal("incorrect submission", err)
	}
	c.IncludeSteps = new(!details)
	publish(t, db, owner, save(t, db, owner, c))
	connect := streamEndpoint(t, db, v.RunID)
	r := bufio.NewScanner(connect(member.UserID).Body)
	var start harness.RunView
	nextNamedFrame(t, r, v.RunID, "run.started", &start)
	if start.IncludeSteps == nil || *start.IncludeSteps != details || len(start.Steps) != 0 {
		t.Fatal("wrong stream policy")
	}
	if details {
		nextNamedFrame(t, r, v.RunID, "run.snapshot", &harness.RunView{})
	}
	startTurn(t, s)
	if details {
		var running harness.RunView
		nextNamedFrame(t, r, v.RunID, "run.snapshot", &running)
		if running.Status != harness.Running || len(running.Steps) != 1 {
			t.Fatal("missing active snapshot")
		}
	}
	close(begin)
	var fragment harness.StepDelta
	checkSource := func() {
		t.Helper()
		if fragment.StepSource != (harness.StepSource{NodeID: "root", IsMainRole: true, RoleName: "主智能体", Kind: "agent.turn"}) {
			t.Fatal("missing main agent metadata on a live fragment")
		}
	}
	if details {
		nextNamedFrame(t, r, v.RunID, "step.thinking", &fragment)
		checkSource()
		if fragment.Text != stepsThinking {
			t.Fatal("missing thinking")
		}
		fragment = harness.StepDelta{}
		nextNamedFrame(t, r, v.RunID, "step.delta", &fragment)
		checkSource()
	} else {
		nextNamedFrame(t, r, v.RunID, "message.delta", &fragment)
		if fragment.StepSource != (harness.StepSource{}) {
			t.Fatal("unexpected step metadata when process output is off")
		}
	}
	if fragment.Text != stepsPrefix {
		t.Fatal("no live text")
	}
	close(resume)
	if details {
		var snap harness.RunView
		nextNamedFrame(t, r, v.RunID, "run.snapshot", &snap)
		if len(snap.Steps) != 1 || snap.Steps[0].Text != stepsAnswer || snap.Steps[0].Thinking != stepsThinking {
			t.Fatal("incorrect final snapshot")
		}
		var result harness.StepContent
		nextNamedFrame(t, r, v.RunID, "step.completed", &result)
		want := snap.Steps[0].StepContent
		want.Thinking = ""
		if result != want || result.StepSource != fragment.StepSource || !result.IsRoleResult || result.Status != harness.Succeeded {
			t.Fatal("main result must match its snapshot, omit thinking and identify its source")
		}
	} else {
		nextNamedFrame(t, r, v.RunID, "message.delta", &fragment)
		if fragment.Text != stepsSuffix {
			t.Fatal("incorrect final delta")
		}
	}
	var end harness.RunView
	nextNamedFrame(t, r, v.RunID, "run.completed", &end)
	if end.Answer != stepsAnswer || end.Status != harness.Succeeded {
		t.Fatal("missing terminal answer")
	}
	if got := snapshot(t, s, member, v.RunID); (len(got.Steps) > 0) != details || got.Answer != stepsAnswer {
		t.Fatal("incorrect reattached view")
	}
	_, messages, _, err := plaza.GetPlazaConversationMessages("10", "30", v.ConversationID, member.UserID, "", 30)
	if err != nil || len(messages) != 2 {
		t.Fatal("missing messages", err)
	}
	for _, m := range messages {
		if m.IncludeSteps == nil || *m.IncludeSteps != details {
			t.Fatal("history policy changed after publish")
		}
	}
	if _, _, _, err = plaza.GetPlazaConversationMessages("10", "30", v.ConversationID, owner.UserID, "", 30); !errors.Is(err, plaza.ErrConversationForbidden) {
		t.Fatal("read another user's history")
	}
}

func testPlazaJSON(t *testing.T, details, async bool) {
	db := database(t)
	c := setupTeam(t, db)
	c.Stream, c.Async, c.IncludeSteps = false, async, new(details)
	publish(t, db, owner, save(t, db, owner, c))
	s := agentService(t, db, func(llm.Request) (llm.Turn, error) { return llm.Turn{Text: stepsAnswer}, nil })
	prior := dbglobal.DB
	dbglobal.DB = db
	t.Cleanup(func() { dbglobal.DB = prior })
	router := gin.New()
	router.Use(func(ctx *gin.Context) { ctx.Set("current_user_id", member.UserID) })
	router.POST("/:workspace_id/apps/:app_id/runs", httpagent.Submit(model.OriginPlaza))
	router.POST("/:workspace_id/apps/:app_id/runs/:run_id/events", httpagent.Events)
	ctx, stop := context.WithTimeout(t.Context(), 6*time.Second)
	defer stop()
	post := func(path, body string, code int) harness.RunView {
		t.Helper()
		res := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/10/apps/30/runs"+path, strings.NewReader(body))
		router.ServeHTTP(res, req)
		var out struct {
			Data harness.RunView `json:"data"`
		}
		if res.Code != code || !strings.HasPrefix(res.Header().Get("Content-Type"), "application/json") || json.Unmarshal(res.Body.Bytes(), &out) != nil || out.Data.Stream || out.Data.Async != async || out.Data.IncludeSteps == nil || *out.Data.IncludeSteps != details {
			t.Fatalf("incorrect JSON policy, HTTP %d", res.Code)
		}
		return out.Data
	}
	var v harness.RunView
	if async {
		v = post("", stepsQuestion, 202)
		if v.Status != harness.Queued || v.Answer != "" || len(v.Steps) != 0 {
			t.Fatal("unexpected async receipt")
		}
		runStep(t, worker(s, "plaza"))
	} else {
		done := make(chan error, 1)
		go func() { done <- worker(s, "plaza").Serve(ctx, false) }()
		defer func() { stop(); <-done }()
		v = post("", stepsQuestion, 200)
		if v.Status != harness.Succeeded || v.Answer != stepsAnswer {
			t.Fatal("sync did not wait for completion")
		}
	}
	final := post("/"+v.RunID+"/events", `{"stream":true}`, 200)
	if final.Status != harness.Succeeded || final.Answer != stepsAnswer || (len(final.Steps) > 0) != details {
		t.Fatal("incorrect final view")
	}
	if details && (len(final.Steps) != 1 || !final.Steps[0].IsRoleResult || !final.Steps[0].IsMainRole || final.Steps[0].NodeID != "root") {
		t.Fatal("missing main result in final JSON")
	}
}

func testPlazaReferencedRoleIDs(t *testing.T) {
	db := database(t)
	parent := team(setupTeam(t, db))
	target := model.Scope{WorkspaceID: "10", AppID: "31", UserID: "21"}
	child := team(initTeam(t, db, target))
	child.RootRole.Prompt = "referenced"
	child.Roles[0].PublicID = new("fact_check")
	publish(t, db, target, save(t, db, target, child))

	parent.Stream, parent.IncludeSteps = true, new(true)
	parent.Roles[0] = cfg.Role{ID: "reviewer", Name: "审校团队", AppID: target.AppID, PublicID: new("review_team")}
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		if len(req.History) == 0 && req.System != "sub" {
			// The model and graph still use the internal IDs, even after
			// expanding the referenced team into this run.
			id := "reviewer"
			if req.System == "referenced" {
				id = "reviewer.reviewer"
			}
			return llm.Turn{Calls: []llm.Call{delegate("delegate", id, "check")}}, nil
		}
		return llm.Turn{Text: "done"}, nil
	})
	run := func(request, alias string) {
		t.Helper()
		parent = save(t, db, owner, parent)
		publish(t, db, owner, parent)
		v, err := s.SubmitAgent(t.Context(), member, model.OriginPlaza, harness.Submission{RequestID: request, Query: "review"})
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"root", alias, alias + ".fact_check", alias, "root"}
		for range want {
			runStep(t, worker(s, "reference"))
		}
		got := snapshot(t, s, member, v.RunID)
		if got.Status != harness.Succeeded || len(got.Steps) != len(want) {
			t.Fatal("unable to use the original delegation graph")
		}
		for i, id := range want {
			if step := got.Steps[i]; step.NodeID != id || step.IsMainRole != (id == "root") || step.NodeRoleID != "" {
				t.Fatalf("incorrect public identity at position %d, want %s", i, id)
			}
		}
	}
	run("custom", "review_team")
	// Only the editor needs the private ID to place the public result on
	// its original graph node.
	draft := debug(t, s, parent)
	for range 5 {
		runStep(t, worker(s, "debug"))
	}
	got := snapshot(t, s, owner, draft.RunID)
	if got.Status != harness.Succeeded || len(got.Steps) != 5 ||
		got.Steps[0].NodeID != "root" || !got.Steps[0].IsMainRole || got.Steps[0].NodeRoleID != "" ||
		got.Steps[1].NodeID != "review_team" || got.Steps[1].NodeRoleID != "reviewer" ||
		got.Steps[2].NodeID != "review_team.fact_check" || got.Steps[2].NodeRoleID != "reviewer.reviewer" {
		t.Fatal("debug snapshot lost the mapping back to the graph")
	}
	parent.Roles[0].PublicID = new("")
	run("reset", "reviewer")
}
