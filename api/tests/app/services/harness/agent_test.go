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

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	httpagent "github.com/allotroper/floqex/api/app/http/controllers/api/v1/agent"
	model "github.com/allotroper/floqex/api/app/models/harness"
	conv "github.com/allotroper/floqex/api/app/models/plaza_chat_conversation"
	msg "github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/app/services/mcp"
	dbglobal "github.com/allotroper/floqex/api/library/database"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
)

var member = model.Scope{WorkspaceID: "10", UserID: "21", AppID: "30"}

func setupTeam(t *testing.T, db *gorm.DB) cfg.Config {
	t.Helper()
	for _, q := range []string{
		"INSERT INTO core_providers(id,workspace_id,provider_name,remark,secret_config,is_available) VALUES(40,10,'test','','{}',true)",
		"INSERT INTO core_provider_models(id,provider_id,model_name,model_type,is_available) VALUES(41,40,'test','llm',true)",
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	return initTeam(t, db, owner)
}
func initTeam(t *testing.T, db *gorm.DB, scope model.Scope) cfg.Config {
	t.Helper()
	blank, ok := cfg.NewTemplate("")
	if !ok {
		t.Fatal("missing blank team template")
	}
	if err := cfg.Initialize(db, scope, blank); err != nil {
		t.Fatal(err)
	}
	c, err := cfg.Get(db, scope)
	if err != nil {
		t.Fatal(err)
	}
	c.RootRole.Prompt = "private prompt"
	c.RootRole.ProviderID = "40"
	c.RootRole.ModelID = "41"
	return c
}
func save(t *testing.T, db *gorm.DB, scope model.Scope, c cfg.Config) cfg.Config {
	t.Helper()
	saved, err := cfg.Save(db, scope, c)
	if err != nil {
		t.Fatal(err)
	}
	return saved
}
func publish(t *testing.T, db *gorm.DB, scope model.Scope, c cfg.Config) cfg.Release {
	t.Helper()
	v, err := cfg.Publish(db, scope, c.Revision)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func agentService(t *testing.T, db *gorm.DB, fn func(llm.Request) (llm.Turn, error)) *harness.Service {
	t.Helper()
	s, err := harness.NewAgentService(db, func(ctx context.Context, db *gorm.DB, req llm.Request) (llm.Turn, error) {
		if req.WorkspaceID != "10" || req.ProviderID != "40" || req.ModelID != "41" {
			t.Errorf("incorrect model scope")
		}
		for _, tool := range req.Tools {
			if tool.Name == "quote" {
				t.Error("removed quote tool advertised to model")
			}
		}
		return fn(req)
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func debug(t *testing.T, s *harness.Service, c cfg.Config) harness.RunView {
	t.Helper()
	v, err := s.SubmitAgent(t.Context(), owner, model.OriginDebug, harness.Submission{RequestID: "debug", DraftRevision: c.Revision, Query: "confidential"})
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func snapshot(t *testing.T, s *harness.Service, scope model.Scope, id string) harness.RunView {
	t.Helper()
	v, err := s.Snapshot(t.Context(), scope, id)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func call(id, name, args string) llm.Call {
	return llm.Call{ID: id, Name: name, Arguments: json.RawMessage(args)}
}
func delegate(id, role, task string) llm.Call {
	data, _ := json.Marshal(map[string]string{"role_id": role, "task": task})
	return call(id, "delegate", string(data))
}

func TestAgentPlazaRecovery(t *testing.T) {
	db := database(t)
	c := save(t, db, owner, team(setupTeam(t, db)))
	release := publish(t, db, owner, c)
	in := harness.Submission{RequestID: "once", Query: "请评审迁移方案"}
	const task = "检查回滚计划"
	const finding = "缺少恢复演练"
	const answer = "建议上线前补充恢复演练"
	ctx := t.Context()
	gen := func(req llm.Request) (llm.Turn, error) {
		if req.System == "sub" {
			if req.Query != task || len(req.History) != 0 || len(req.Tools) != 0 {
				t.Error("reviewer received unexpected context or capabilities")
			}
			return llm.Turn{Text: finding}, nil
		}
		if req.System != "private prompt" {
			return llm.Turn{}, errors.New("running task switched version")
		}
		if len(req.History) == 0 {
			if len(req.Tools) != 1 || req.Tools[0].Name != "delegate" {
				t.Error("expected only the configured delegation capability")
			}
			return llm.Turn{Calls: []llm.Call{delegate("review", "reviewer", task)}}, nil
		}
		if len(req.History) != 1 || len(req.History[0].Calls) != 1 || req.History[0].Calls[0].ID != "review" ||
			len(req.History[0].Results) != 1 || req.History[0].Results[0] != finding {
			return llm.Turn{}, errors.New("lost delegated review")
		}
		return llm.Turn{Text: answer}, nil
	}
	s := agentService(t, db, gen)
	v, err := s.SubmitAgent(ctx, member, model.OriginPlaza, in)
	if err != nil || v.VersionID != release.VersionID || v.ConversationID == "" {
		t.Fatal("submit", err)
	}
	c.RootRole.Prompt = "new"
	c.Roles[0].Prompt = "new reviewer"
	c = save(t, db, owner, c)
	publish(t, db, owner, c)
	replay, err := s.SubmitAgent(ctx, member, model.OriginPlaza, in)
	if err != nil || replay.RunID != v.RunID || replay.ConversationID != v.ConversationID {
		t.Fatal("duplicate", err)
	}
	in.Query = "changed"
	if _, err = s.SubmitAgent(ctx, member, model.OriginPlaza, in); !errors.Is(err, harness.ErrConflict) {
		t.Fatal("same key changed", err)
	}
	count(t, db, &conv.PlazaChatConversation{}, 1)
	count(t, db, &msg.PlazaChatMessage{}, 1)
	for _, scope := range []model.Scope{owner, {WorkspaceID: "11", UserID: "21", AppID: "30"}, {WorkspaceID: "10", UserID: "21", AppID: "31"}} {
		if _, err = s.Snapshot(ctx, scope, v.RunID); !errors.Is(err, harness.ErrDenied) {
			t.Fatal("read across boundaries", err)
		}
		if _, err = s.Control(ctx, scope, v.RunID, harness.Command{Action: "pause", CommandID: "stop", ExpectedRevision: 1}); !errors.Is(err, harness.ErrDenied) {
			t.Fatal("changed someone else's task", err)
		}
	}
	if _, err = s.SubmitAgent(ctx, owner, model.OriginPlaza, harness.Submission{RequestID: "other", Query: "other", ConversationID: v.ConversationID}); !errors.Is(err, harness.ErrDenied) {
		t.Fatal("cross-user chat", err)
	}
	runStep(t, worker(s, "before"))
	runStep(t, worker(s, "before"))
	count(t, db, &model.Checkpoint{}, 2)
	count(t, db, &msg.PlazaChatMessage{}, 1)
	s = agentService(t, db, gen)
	runStep(t, worker(s, "after"))
	final := snapshot(t, s, member, v.RunID)
	if final.Status != harness.Succeeded || final.Answer != answer || final.VersionID != release.VersionID || len(final.Steps) != 3 ||
		final.Steps[1].NodeID != "reviewer" || final.Steps[1].ParentID != "root" || final.Steps[2].TaskID != "root" {
		t.Fatal("final", final.Status, final.ErrorCode)
	}
	count(t, db, &model.Checkpoint{}, 3)
	count(t, db, &msg.PlazaChatMessage{}, 2)
	count(t, db, &model.Run{}, 1)
	for range 2 {
		events, err := s.Events(ctx, member, v.RunID, 2)
		if err != nil || int64(len(events)) != final.LastSeq-2 || events[0].Seq != 3 || events[len(events)-1].Status != harness.Succeeded {
			t.Fatal("replay", err)
		}
	}
	s = agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		if !strings.Contains(req.Query, answer) || strings.Contains(req.Query, finding) || req.System != "new" {
			t.Error("missing history or wrong version")
		}
		return llm.Turn{Text: "follow-up"}, nil
	})
	if _, err = s.SubmitAgent(ctx, member, model.OriginPlaza, harness.Submission{RequestID: "again", Query: "追问", ConversationID: v.ConversationID}); err != nil {
		t.Fatal(err)
	}
	runStep(t, worker(s, "after"))
	count(t, db, &conv.PlazaChatConversation{}, 1)
	count(t, db, &msg.PlazaChatMessage{}, 4)
}

func TestAgentControl(t *testing.T) {
	db := database(t)
	c := save(t, db, owner, setupTeam(t, db))
	start, release := make(chan struct{}), make(chan struct{})
	var attempts atomic.Int32
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		if attempts.Add(1) == 1 {
			close(start)
			<-release
			return llm.Turn{Text: "late"}, nil
		}
		return llm.Turn{Text: "fresh"}, nil
	})
	v := debug(t, s, c)
	ctx := t.Context()
	done := make(chan error, 1)
	go func() { _, err := worker(s, "old").Once(ctx); done <- err }()
	select {
	case <-start:
	case err := <-done:
		t.Fatal("no model call", err)
	case <-time.After(time.Second * 5):
		t.Fatal("worker did not start")
	}
	v = snapshot(t, s, owner, v.RunID)
	cmd := harness.Command{CommandID: "pause", ExpectedRevision: v.Revision, Action: "pause"}
	paused, err := s.Control(ctx, owner, v.RunID, cmd)
	close(release)
	if err != nil || paused.Status != harness.Paused {
		t.Fatal("pause", err)
	}
	if err := <-done; !errors.Is(err, harness.ErrLeaseLost) {
		t.Fatal("stale result accepted", err)
	}
	if ok, err := worker(s, "next").Once(ctx); ok || err != nil {
		t.Fatal("paused work claimed")
	}
	if again, err := s.Control(ctx, owner, v.RunID, cmd); err != nil || again.Revision != paused.Revision {
		t.Fatal("duplicate command", err)
	}
	cmd.Action = "cancel"
	if _, err = s.Control(ctx, owner, v.RunID, cmd); !errors.Is(err, harness.ErrConflict) {
		t.Fatal("changed command", err)
	}
	cmd.CommandID = "different"
	if _, err = s.Control(ctx, owner, v.RunID, cmd); !errors.Is(err, harness.ErrConflict) {
		t.Fatal("stale revision", err)
	}
	if _, err = s.Control(ctx, owner, v.RunID, harness.Command{CommandID: "resume", ExpectedRevision: paused.Revision, Action: "resume"}); err != nil {
		t.Fatal(err)
	}
	runStep(t, worker(s, "next"))
	if v = snapshot(t, s, owner, v.RunID); v.Answer != "fresh" {
		t.Fatal("resume", v.Status)
	}
	count(t, db, &msg.PlazaChatMessage{}, 0)
	v, err = s.SubmitAgent(ctx, owner, model.OriginDebug, harness.Submission{RequestID: "second", DraftRevision: c.Revision, Query: "cancel me"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Control(ctx, owner, v.RunID, harness.Command{CommandID: "cancel", ExpectedRevision: v.Revision, Action: "cancel"}); err != nil {
		t.Fatal(err)
	}
	if ok, err := worker(s, "next").Once(ctx); ok || err != nil || attempts.Load() != 2 {
		t.Fatal("canceled task dispatched")
	}
}

func TestAgentRunHTTP(t *testing.T) {
	db := database(t)
	tools := newTools(t, db)
	c := save(t, db, owner, tools.config)
	prior := dbglobal.DB
	dbglobal.DB = db
	t.Cleanup(func() { dbglobal.DB = prior })
	s := agentService(t, db, func(llm.Request) (llm.Turn, error) { return llm.Turn{Text: "answer"}, nil })
	v := debug(t, s, c)
	runStep(t, worker(s, "w"))
	router := gin.New()
	group := router.Group("/:workspace_id/apps/:app_id")
	group.Use(func(c *gin.Context) { c.Set("current_user_id", c.GetHeader("owner")) })
	group.POST("/debug", httpagent.Submit(model.OriginDebug))
	group.POST("/runs", httpagent.Submit(model.OriginPlaza))
	group.POST("/:run_id/events", httpagent.Events)
	group.GET("/:run_id", httpagent.Snapshot)
	group.GET("/submissions/:request_id", httpagent.FindSubmission)
	request := func(user, method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/10/apps/30/"+path, strings.NewReader(body))
		req.Header.Set("owner", user)
		router.ServeHTTP(w, req)
		if strings.Contains(w.Body.String(), "private prompt") {
			t.Fatal("prompt exposed")
		}
		return w
	}
	for range 2 {
		w := request("20", http.MethodPost, v.RunID+"/events", `{"after_seq":1}`)
		if w.Code != 200 || strings.Count(w.Body.String(), "data: ") != 2 || !strings.Contains(w.Body.String(), `"answer":"answer"`) {
			t.Fatal("bad stream", w.Code, w.Body.String())
		}
	}
	if w := request("20", "GET", "submissions/debug", ""); w.Code != 200 || !strings.Contains(w.Body.String(), v.RunID) {
		t.Fatal("request lookup", w.Code)
	}
	if w := request("21", "GET", "submissions/debug", ""); w.Code != 404 {
		t.Fatal("foreign lookup", w.Code)
	}
	if w := request("21", "GET", v.RunID, ""); w.Code != 404 {
		t.Fatal("other user", w.Code)
	}
	if w := request("20", "POST", "debug", fmt.Sprintf(`{"steps":[],"query":"x","request_id":"abc","draft_revision":%d}`, c.Revision)); w.Code != 422 {
		t.Fatal("arbitrary commands", w.Code)
	}
	if w := request("20", "POST", "debug", `{"query":"x","request_id":"abc","draft_revision":1}`); w.Code != 409 {
		t.Fatal("outdated debug", w.Code)
	}

	c.RootRole.MCPBindings = []mcp.Binding{tools.bindings["lookup"].Latest()}
	c = save(t, db, owner, c)
	publish(t, db, owner, c)
	if _, err := tools.reviewLookup("auto", false); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ user, path, body string }{
		{owner.UserID, "debug", fmt.Sprintf(`{"query":"x","request_id":"unavailable","draft_revision":%d}`, c.Revision)},
		{member.UserID, "runs", `{"query":"x","request_id":"unavailable"}`},
	} {
		w := request(tc.user, http.MethodPost, tc.path, tc.body)
		var result struct {
			Status  int
			Message string
		}
		if w.Code != http.StatusUnprocessableEntity || json.Unmarshal(w.Body.Bytes(), &result) != nil ||
			result.Status != 1 || result.Message != cfg.ErrMCPUnavailable.Error() {
			t.Errorf("%s: expected public MCP binding guidance, HTTP %d", tc.path, w.Code)
		}
	}
	count(t, db, &model.Run{}, 1)
}

func testAgentPostgresSubmission(t *testing.T, db, other *gorm.DB) {
	t.Helper()
	c, err := cfg.Get(db, owner)
	if err != nil {
		t.Fatal(err)
	}
	publish(t, db, owner, c)
	gen := func(req llm.Request) (llm.Turn, error) { return llm.Turn{Text: "ok"}, nil }
	first, second := agentService(t, db, gen), agentService(t, other, gen)
	type result struct {
		v   harness.RunView
		err error
	}
	results := make(chan result, 2)
	ctx := t.Context()
	for _, s := range []*harness.Service{first, second} {
		go func() {
			v, err := s.SubmitAgent(ctx, member, model.OriginPlaza, harness.Submission{Query: "same question", RequestID: "lost"})
			results <- result{v, err}
		}()
	}
	a, b := <-results, <-results
	if a.err != nil || b.err != nil || a.v.RunID != b.v.RunID || a.v.ConversationID == "" || a.v.ConversationID != b.v.ConversationID {
		t.Fatal("duplicate submission", a.err, b.err)
	}
	count(t, db, &conv.PlazaChatConversation{}, 1)
	count(t, db, &msg.PlazaChatMessage{}, 1)
	runStep(t, worker(second, "postgres"))
	count(t, db, &msg.PlazaChatMessage{}, 2)
	if v, err := first.FindSubmission(ctx, member, "lost"); err != nil || v.Answer != "ok" {
		t.Fatal("lookup", err)
	}
}

func TestAgentCommitFailure(t *testing.T) {
	db := database(t)
	c := save(t, db, owner, setupTeam(t, db))
	publish(t, db, owner, c)
	s := agentService(t, db, func(llm.Request) (llm.Turn, error) { return llm.Turn{Text: "ok"}, nil })
	ctx := t.Context()
	v, err := s.SubmitAgent(ctx, member, model.OriginPlaza, harness.Submission{RequestID: "delivery", Query: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("CREATE TRIGGER fail_answer BEFORE INSERT ON plaza_chat_messages WHEN NEW.role='assistant' BEGIN SELECT RAISE(ABORT,'unavailable'); END").Error; err != nil {
		t.Fatal(err)
	}
	if _, err = worker(s, "one").Once(ctx); err == nil {
		t.Fatal("failed persistence reported success")
	}
	if v = snapshot(t, s, member, v.RunID); v.Status != harness.Running || v.Answer != "" {
		t.Fatal("uncommitted reply visible")
	}
	count(t, db, &model.Checkpoint{}, 0)
	count(t, db, &msg.PlazaChatMessage{}, 1)
	count(t, db, &model.Event{}, 2)
	if err = db.Exec("DROP TRIGGER fail_answer").Error; err != nil {
		t.Fatal(err)
	}
	expire(t, db)
	runStep(t, worker(s, "replacement"))
	if v = snapshot(t, s, member, v.RunID); v.Status != harness.Succeeded || v.Answer != "ok" {
		t.Fatal("no reply after takeover")
	}
	count(t, db, &msg.PlazaChatMessage{}, 2)
}
