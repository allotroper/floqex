package harness_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/external"
	model "github.com/allotroper/floqex/api/app/models/harness"
	conv "github.com/allotroper/floqex/api/app/models/plaza_chat_conversation"
	msg "github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/app/services/skills"
	dbglobal "github.com/allotroper/floqex/api/library/database"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func issueAPIKey(t *testing.T, db *gorm.DB, scopes ...string) (apikey.View, string) {
	t.Helper()
	return issueAPIKeyFor(t, db, owner.UserID, scopes...)
}

func issueAPIKeyFor(t *testing.T, db *gorm.DB, issuerID string, scopes ...string) (apikey.View, string) {
	t.Helper()
	t.Setenv("APPENV_API_KEY_ENCRYPTION_KEY", strings.Repeat("x", 32))
	if err := db.Exec("INSERT INTO workspaces(id,name,type) VALUES (10,'test','team') ON CONFLICT DO NOTHING").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE workspace_has_users SET role='owner' WHERE id=1").Error; err != nil {
		t.Fatal(err)
	}
	key, token, err := apikey.Create(db, owner.WorkspaceID, issuerID, apikey.Input{
		Name: "test", AppIDs: []string{owner.AppID}, Scopes: scopes,
	})
	if err != nil {
		t.Fatal(err)
	}
	return key, token
}

func newAPIKey(t *testing.T, db *gorm.DB) model.Scope {
	t.Helper()
	key, _ := issueAPIKey(t, db, apikey.ScopeRun, apikey.ScopeRunsRead)
	scope := owner
	scope.UserID = key.ID
	return scope
}

func checkConversationID(t *testing.T, id string) {
	t.Helper()
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n < 1 || strconv.FormatInt(n, 10) != id {
		t.Fatal("expected a positive decimal conversation ID")
	}
}

func TestHarnessAPIRun(t *testing.T) {
	db := database(t)
	testHarnessAPIRun(t, db, db)
	t.Run("private planning", func(t *testing.T) {
		db := database(t)
		c := team(setupTeam(t, db))
		c.Stream = true
		publish(t, db, owner, save(t, db, owner, c))
		scope := newAPIKey(t, db)
		s := agentService(t, db, nil)
		run, err := s.SubmitAPI(t.Context(), scope, "plan", "question")
		if err != nil {
			t.Fatal(err)
		}
		// The internal console may already show the root's text while the
		// model can still delegate. It cannot yet be a public API delta.
		if err := db.Model(&model.Run{}).Where("id=?", run.RunID).Update("status", harness.Running).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&model.Step{}).Where("run_id=?", run.RunID).Updates(map[string]any{
			"status": harness.Running, "public_text": "private plan", "lease_until": time.Now().Add(time.Minute).UnixMilli(),
		}).Error; err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
		defer cancel()
		started := false
		got, err := s.RunAPI(ctx, scope, "plan", "question", func(string) error {
			started = true
			return nil
		}, func(string) error {
			return errors.New("exposed a private preview")
		})
		if !started || !errors.Is(err, context.DeadlineExceeded) || got.Answer != "" {
			t.Fatal("should wait for the committed answer", err)
		}
	})
}

func testHarnessAPIRun(t *testing.T, db, workerDB *gorm.DB) {
	t.Helper()
	c := setupTeam(t, db)
	c.Stream = true
	c = save(t, db, owner, c)
	publish(t, db, owner, c)
	key, _ := issueAPIKey(t, db, apikey.ScopeRun)
	scope := owner
	scope.UserID = key.ID
	release := make(chan struct{})
	s := agentService(t, db, nil)
	w, err := harness.NewStreamingAgentService(workerDB, func(ctx context.Context, _ *gorm.DB, req llm.Request, emit, think func(string) error) (llm.Turn, error) {
		if err := think("private thinking"); err != nil {
			return llm.Turn{}, err
		}
		const first = "<think>private reasoning</think>第一段"
		if err := emit(first); err != nil {
			return llm.Turn{}, err
		}
		// A reader that only replays the committed result cannot unblock this turn.
		select {
		case <-ctx.Done():
			return llm.Turn{}, ctx.Err()
		case <-release:
			return llm.Turn{Text: first + "第二段"}, emit("第二段")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	v, err := s.SubmitAPI(ctx, scope, "once", "question")
	if err != nil {
		t.Fatal(err)
	}
	// An edit and republish cannot change the delivery mode of an existing run.
	c.Stream, c.Async = false, true
	c = save(t, db, owner, c)
	publish(t, db, owner, c)
	readCtx, stopRead := context.WithCancel(ctx)
	defer stopRead()
	if _, err := s.RunAPI(readCtx, scope, "once", "question", func(string) error {
		stopRead()
		return nil
	}, nil); !errors.Is(err, context.Canceled) {
		t.Fatal("disconnect did not cancel the reader", err)
	}
	var done <-chan error
	var chunks []string
	got, err := s.RunAPI(ctx, scope, "once", "question", func(id string) error {
		if id != v.RunID || done != nil {
			t.Fatal("wrong or repeated start")
		}
		done = startTurn(t, w)
		return nil
	}, func(text string) error {
		chunks = append(chunks, text)
		if len(chunks) == 1 {
			close(release)
		}
		return nil
	})
	if err != nil || got.Status != harness.Succeeded || got.Answer != "第一段第二段" || strings.Join(chunks, ",") != "第一段,第二段" {
		t.Fatal("missing live public text or incorrect final result", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	disconnect := errors.New("test client disconnected")
	if _, err := s.RunAPI(ctx, scope, "once", "question", func(string) error { return nil }, func(string) error {
		return disconnect
	}); !errors.Is(err, disconnect) {
		t.Fatal("reader ignored disconnect", err)
	}
	unexpected := func(string) error { return errors.New("async submission started a stream") }
	accepted, err := s.RunAPI(ctx, scope, "async", "question", unexpected, unexpected)
	if err != nil || accepted.RunID == "" || !accepted.Async || accepted.Status != harness.Queued {
		t.Fatal("did not accept without an active worker", err)
	}
	checkConversationID(t, accepted.ConversationID)
	c.Stream, c.Async = true, false
	publish(t, db, owner, save(t, db, owner, c))
	runStep(t, worker(w, "async"))
	got, err = s.RunAPI(ctx, scope, "async", "question", unexpected, unexpected)
	accepted.Status = harness.Succeeded
	if err != nil || !reflect.DeepEqual(got, accepted) || got.Answer != "" || got.ErrorCode != "" {
		t.Fatal("async replay changed mode or exposed the result", err)
	}
	got, err = s.RunAPI(ctx, scope, "once", "question", func(string) error {
		return apikey.Revoke(db, "10", "20", scope.UserID, key.Revision)
	}, func(string) error {
		t.Error("delivered answer after revocation")
		return nil
	})
	if !errors.Is(err, harness.ErrDenied) || got.Answer != "" {
		t.Fatal("reader failed to recheck access", err)
	}
	count(t, db, &model.Run{}, 2)
}

func TestHarnessAPIHTTP(t *testing.T) {
	db := database(t)
	previous := dbglobal.DB
	dbglobal.DB = db
	t.Cleanup(func() { dbglobal.DB = previous })
	c := save(t, db, owner, setupTeam(t, db))
	publish(t, db, owner, c)
	key, token := issueAPIKey(t, db, apikey.ScopeRun)
	_, other := issueAPIKey(t, db, apikey.ScopeRun, apikey.ScopeRunsRead)
	_, catalog := issueAPIKey(t, db, apikey.ScopeRead)
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		if strings.Contains(req.Query, "private reasoning") || (req.Query != "async-alone" && strings.Contains(req.Query, "async-alone")) {
			t.Error("model received private reasoning or another conversation's history")
		}
		switch {
		case req.Query == "fail", strings.HasSuffix(req.Query, "failed-turn"):
			return llm.Turn{}, errors.New("private model failure")
		case req.Query == "async-alone", req.Query == "private question":
			return llm.Turn{Text: "<think>private reasoning</think>final answer"}, nil
		case strings.Contains(req.Query, "round-three"):
			if strings.Contains(req.Query, "failed-turn") {
				t.Error("failed turn became conversation history")
			}
			for _, marker := range []string{"private question", "final answer", "round-two", "second answer", "round-three"} {
				if strings.Count(req.Query, marker) != 1 {
					t.Error("missing or duplicated conversation turn", marker)
				}
			}
			return llm.Turn{Text: "third answer"}, nil
		case strings.Contains(req.Query, "round-two"):
			if strings.Count(req.Query, "private question") != 1 || strings.Count(req.Query, "final answer") != 1 {
				t.Error("second turn missing original question or answer")
			}
			return llm.Turn{Text: "second answer"}, nil
		default:
			t.Error("unexpected conversation history or model request")
			return llm.Turn{}, errors.New("unexpected model request")
		}
	})
	router := gin.New()
	external.RegisterAgents(router.Group("/v1"))
	const path = "/v1/external/agents/30/runs"
	serve := func(method, url, secret, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		req := httptest.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s status=%d want=%d or missing cache control", method, url, w.Code, want)
		}
		if strings.Contains(w.Body.String(), "private") || (want != http.StatusOK && strings.Contains(w.Body.String(), "final answer")) {
			t.Fatal("HTTP response exposed private data or unauthorized answer")
		}
		return w
	}
	checkMode := func(stream, async bool) {
		t.Helper()
		w := serve(http.MethodGet, "/v1/external/agents", catalog, "", http.StatusOK)
		var response struct {
			Data struct {
				Agents []struct {
					ID     string
					Stream *bool
					Async  bool
				}
			}
		}
		if json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Data.Agents) != 1 {
			t.Fatal("missing published agent")
		}
		agent := response.Data.Agents[0]
		if agent.ID != owner.AppID || agent.Stream == nil || *agent.Stream != stream || agent.Async != async {
			t.Fatal("catalog did not reflect the published delivery mode")
		}
	}
	request := func(method, url, secret, body string, want int, events ...string) harness.APIResult {
		t.Helper()
		w := serve(method, url, secret, body, want)
		if len(events) > 0 {
			if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") || !w.Flushed {
				t.Fatal("missing SSE headers or flush")
			}
			var text string
			var start, result harness.APIResult
			scanner := bufio.NewScanner(w.Body)
			for scanner.Scan() {
				line, ok := strings.CutPrefix(scanner.Text(), "data:")
				if !ok {
					continue
				}
				var frame struct {
					Type string          `json:"type"`
					Data json.RawMessage `json:"data"`
				}
				if json.Unmarshal([]byte(line), &frame) != nil || len(events) == 0 || frame.Type != events[0] {
					t.Fatalf("unexpected stream event %q", frame.Type)
				}
				events = events[1:]
				switch frame.Type {
				case "run.started":
					if json.Unmarshal(frame.Data, &start) != nil || start.RunID == "" {
						t.Fatal("missing run ID")
					}
					checkConversationID(t, start.ConversationID)
				case "message.delta":
					var delta struct{ Text string }
					if json.Unmarshal(frame.Data, &delta) != nil || delta.Text == "" {
						t.Fatal("missing message delta")
					}
					text += delta.Text
				default:
					if json.Unmarshal(frame.Data, &result) != nil || result.RunID != start.RunID || result.Answer != text {
						t.Fatal("incorrect stream terminal result")
					}
					if frame.Type == "run.completed" && result.ConversationID != start.ConversationID {
						t.Fatal("stream changed conversation ID")
					}
				}
			}
			if scanner.Err() != nil || len(events) != 0 {
				t.Fatal("incomplete stream")
			}
			return result
		}
		if want >= 400 {
			return harness.APIResult{}
		}
		if want == http.StatusAccepted && (strings.Contains(w.Body.String(), `"answer"`) || strings.Contains(w.Body.String(), `"error_code"`)) {
			t.Fatal("async response contained result fields")
		}
		var response struct {
			Status  int               `json:"status"`
			Message string            `json:"message"`
			Data    harness.APIResult `json:"data"`
		}
		decoder := json.NewDecoder(w.Body)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&response) != nil || response.Status != 0 || response.Data.RunID == "" {
			t.Fatal("unexpected API response")
		}
		checkConversationID(t, response.Data.ConversationID)
		return response.Data
	}
	turn := func(id, query, requestID string) string {
		body, _ := json.Marshal(map[string]string{"query": query, "conversation_id": id, "request_id": requestID})
		return string(body)
	}
	const body = `{"query":"private question","request_id":"once"}`
	checkMode(false, false)
	request(http.MethodPost, path, token, `{"query":"question","personal_skills":[]}`, http.StatusBadRequest)
	request(http.MethodPost, path, token, `{"query":"question","async":true}`, http.StatusBadRequest)
	request(http.MethodPost, path, token, turn("123", "unknown", "unknown"), http.StatusNotFound)
	for _, id := range []string{"0", "-1", "01", "invalid"} {
		request(http.MethodPost, path, token, turn(id, "invalid", "invalid"), http.StatusUnprocessableEntity)
	}
	for _, field := range []string{`"workflow":{"binding_id":"menu"}`, `"binding_id":"menu"`, `"mode":"direct"`, `"workflow_id":"50"`} {
		request(http.MethodPost, path, token, `{"query":"question",`+field+`}`, http.StatusBadRequest)
	}
	request(http.MethodPost, path, token, `{"query":"question","inputs":{}}`, http.StatusUnprocessableEntity)
	request(http.MethodPost, path, token, `{"query":"question","inputs":null}`, http.StatusUnprocessableEntity)
	// Submit before starting the worker, then retry after it finishes under
	// a newer release. A submit-only key cannot use replay to read the answer.
	c.Async = true
	c = save(t, db, owner, c)
	checkMode(false, false)
	publish(t, db, owner, c)
	checkMode(false, true)
	const asyncBody = `{"query":"async-alone","request_id":"async"}`
	accepted := request(http.MethodPost, path, token, asyncBody, http.StatusAccepted)
	if accepted.Status != harness.Queued {
		t.Fatal("unexpected async submission status")
	}
	if retry := request(http.MethodPost, path, token, asyncBody, http.StatusAccepted); !reflect.DeepEqual(retry, accepted) {
		t.Fatal("replayed submission opened a new conversation")
	}
	request(http.MethodPost, path, token, turn(accepted.ConversationID, "early", "early"), http.StatusConflict)
	request(http.MethodPost, path, other, turn(accepted.ConversationID, "cross key", "other"), http.StatusNotFound)
	asyncURL := path + "/" + accepted.RunID
	request(http.MethodGet, asyncURL, token, "", http.StatusForbidden)
	request(http.MethodGet, asyncURL, other, "", http.StatusNotFound)
	c.Async = false
	c = save(t, db, owner, c)
	publish(t, db, owner, c)
	checkMode(false, false)
	runStep(t, worker(s, "async"))
	if got := request(http.MethodPost, path, token, asyncBody, http.StatusAccepted); got.RunID != accepted.RunID || got.Status != harness.Succeeded || got.ConversationID != accepted.ConversationID {
		t.Fatal("async replay did not preserve the original run")
	}
	work, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- worker(s, "http").Serve(work, false) }()
	t.Cleanup(func() {
		stop()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Error("test worker", err)
		}
	})
	v := request(http.MethodPost, path, token, body, http.StatusOK)
	if v.Status != harness.Succeeded || v.Answer != "final answer" || v.ConversationID == accepted.ConversationID {
		t.Fatal("missing synchronous answer")
	}
	request(http.MethodPost, path, token, `{"query":"changed","request_id":"once"}`, http.StatusConflict)
	request(http.MethodPost, path, token, turn(v.ConversationID, "private question", "once"), http.StatusConflict)
	request(http.MethodPost, path, other, turn(v.ConversationID, "cross key", "other"), http.StatusNotFound)
	secondBody := turn(v.ConversationID, "round-two", "second")
	second := request(http.MethodPost, path, token, secondBody, http.StatusOK)
	if second.ConversationID != v.ConversationID || second.RunID == v.RunID || second.Answer != "second answer" {
		t.Fatal("failed to continue the conversation")
	}
	request(http.MethodPost, path, token, turn(accepted.ConversationID, "round-two", "second"), http.StatusConflict)
	request(http.MethodPost, path, token, turn(v.ConversationID, "failed-turn", "failed"), http.StatusBadGateway)
	c.Stream = true
	c = save(t, db, owner, c)
	checkMode(false, false)
	publish(t, db, owner, c)
	checkMode(true, false)
	replay := request(http.MethodPost, path, token, body, http.StatusOK)
	if !reflect.DeepEqual(replay, v) {
		t.Fatal("invalid replay response")
	}
	if retry := request(http.MethodPost, path, token, secondBody, http.StatusOK); !reflect.DeepEqual(retry, second) {
		t.Fatal("failed to replay the conversation turn")
	}
	stream := request(http.MethodPost, path, token, turn(v.ConversationID, "round-three", "third"), http.StatusOK, "run.started", "message.delta", "run.completed")
	if stream.Status != harness.Succeeded || stream.Answer != "third answer" || stream.RunID == v.RunID || stream.ConversationID != v.ConversationID {
		t.Fatal("missing streamed answer")
	}
	failed := request(http.MethodPost, path, token, `{"query":"fail"}`, http.StatusOK, "run.started", "run.failed")
	if failed.Status != harness.Failed || failed.ErrorCode == "" || failed.Answer != "" {
		t.Fatal("missing stream failure")
	}
	url := path + "/" + v.RunID
	request(http.MethodGet, url, token, "", http.StatusForbidden)
	request(http.MethodGet, url, other, "", http.StatusNotFound)
	// Preserve ownership but exchange the submit permission for read access.
	if _, err := apikey.Update(db, "10", "20", key.ID, apikey.Input{
		Name: key.Name, AppIDs: key.AppIDs, Scopes: []string{apikey.ScopeRunsRead}, Enabled: new(true), Revision: key.Revision,
	}); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPost, path, token, body, http.StatusForbidden)
	if got := request(http.MethodGet, asyncURL, token, "", http.StatusOK); got.RunID != accepted.RunID || got.Status != harness.Succeeded || got.Answer != "final answer" || got.ConversationID != accepted.ConversationID {
		t.Fatal("missing async answer after granting runs:read")
	}
	got := request(http.MethodGet, url, token, "", http.StatusOK)
	if !reflect.DeepEqual(got, v) {
		t.Fatal("missing final answer")
	}
	count(t, db, &model.Run{}, 6)
	count(t, db, &conv.PlazaChatConversation{}, 0)
	count(t, db, &msg.PlazaChatMessage{}, 0)
}

func TestHarnessAPIIsolation(t *testing.T) {
	db := database(t)
	testHarnessAPIIsolation(t, db, db)
}

func testHarnessAPIIsolation(t *testing.T, db, workerDB *gorm.DB) {
	t.Helper()
	c := save(t, db, owner, team(setupTeam(t, db)))
	publish(t, db, owner, c)
	c.RootRole.Prompt = "new draft"
	c = save(t, db, owner, c)
	first, second := newAPIKey(t, db), newAPIKey(t, db)
	ctx := t.Context()
	s := agentService(t, db, nil)
	w := agentService(t, workerDB, func(req llm.Request) (llm.Turn, error) {
		if req.System == "sub" {
			return llm.Turn{Text: "internal review"}, nil
		}
		if req.System != "private prompt" || req.Query != "question" || len(req.Tools) != 1 || req.Tools[0].Name != "delegate" {
			t.Error("wrong release, history or tools")
		}
		if len(req.History) == 0 {
			return llm.Turn{Calls: []llm.Call{delegate("r", "reviewer", "review")}}, nil
		}
		return llm.Turn{Text: "<think>hidden</think>answer"}, nil
	})
	v, err := s.SubmitAPI(ctx, first, "once", "question")
	if err != nil || v.RunID == "" || v.Status != harness.Queued || v.Answer != "" {
		t.Fatal("submit", err)
	}
	if _, err = s.SubmitAPI(ctx, first, "once", "different"); !errors.Is(err, harness.ErrConflict) {
		t.Fatal("changed request", err)
	}
	if _, err = s.SubmitAgent(ctx, first, model.OriginAPI, harness.Submission{RequestID: "other", Query: "other"}); !errors.Is(err, harness.ErrDenied) {
		t.Fatal("ordinary submission accepted API origin", err)
	}
	if _, err = s.Snapshot(ctx, first, v.RunID); !errors.Is(err, harness.ErrDenied) {
		t.Fatal("API run exposed as ordinary snapshot", err)
	}
	if _, err = s.Run(ctx, first, v.RunID); !errors.Is(err, harness.ErrDenied) {
		t.Fatal("API run exposed through generic scheduler", err)
	}
	publish(t, db, owner, c)
	for range 3 {
		runStep(t, worker(w, "api"))
	}
	got, err := s.APIResult(ctx, first, v.RunID)
	if err != nil || got.Status != harness.Succeeded || got.Answer != "answer" || got.RunID != v.RunID || got.ErrorCode != "" {
		t.Fatal("unexpected result", got.Status, got.ErrorCode, err)
	}
	replay, err := s.SubmitAPI(ctx, first, "once", "question")
	if err != nil || replay.RunID != v.RunID || replay.Status != harness.Succeeded || replay.Answer != "" {
		t.Fatal("replay exposed answer or failed to deduplicate", err)
	}
	for _, scope := range []model.Scope{owner, second, {UserID: first.UserID, WorkspaceID: "11", AppID: "30"}, {UserID: first.UserID, WorkspaceID: "10", AppID: "31"}} {
		if _, err = s.APIResult(ctx, scope, v.RunID); !errors.Is(err, harness.ErrDenied) {
			t.Fatal("cross-scope result", err)
		}
	}
	other, err := s.SubmitAPI(ctx, second, "once", "second question")
	if err != nil || other.RunID == v.RunID {
		t.Fatal("idempotency was shared across keys", err)
	}
	count(t, db, &model.Run{}, 2)
	count(t, db, &conv.PlazaChatConversation{}, 0)
	count(t, db, &msg.PlazaChatMessage{}, 0)

	// Even an authorized second app, or a Plaza conversation belonging to
	// the key issuer, cannot share this API conversation.
	checkConversationID(t, got.ConversationID)
	c.Async = true
	publish(t, db, owner, save(t, db, owner, c))
	target := model.Scope{WorkspaceID: "10", AppID: "31", UserID: "21"}
	secondApp := initTeam(t, db, target)
	secondApp.Async = true
	publish(t, db, target, save(t, db, target, secondApp))
	if _, err := apikey.Update(db, "10", "20", first.UserID, apikey.Input{
		Name: "both", AppIDs: []string{"30", "31"}, Scopes: []string{apikey.ScopeRun, apikey.ScopeRunsRead}, Enabled: new(true), Revision: 1,
	}); err != nil {
		t.Fatal(err)
	}
	plaza, err := s.SubmitAgent(ctx, owner, model.OriginPlaza, harness.Submission{RequestID: "plaza", Query: "private"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	in := harness.APIRequest{RequestID: "next", Query: "follow up", ConversationID: got.ConversationID}
	otherScope := first
	otherScope.AppID = target.AppID
	if _, err := s.RunAPIChat(ctx, otherScope, in, harness.APIStream{}); !errors.Is(err, harness.ErrDenied) {
		t.Fatal("continued a conversation across apps", err)
	}
	plazaInput := in
	plazaInput.ConversationID = plaza.ConversationID
	if _, err := s.RunAPIChat(ctx, first, plazaInput, harness.APIStream{}); !errors.Is(err, harness.ErrDenied) {
		t.Fatal("API key continued a Plaza conversation", err)
	}
	if _, err := s.SubmitAgent(ctx, owner, model.OriginPlaza, harness.Submission{RequestID: "api", Query: "other", ConversationID: got.ConversationID}); !errors.Is(err, harness.ErrDenied) {
		t.Fatal("Plaza continued an API conversation", err)
	}

	// The PostgreSQL variant submits these on independent connections.
	type result struct {
		in  harness.APIRequest
		run harness.APIResult
		err error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	for i, svc := range []*harness.Service{s, w} {
		req := in
		req.RequestID += strconv.Itoa(i)
		go func() {
			<-start
			run, err := svc.RunAPIChat(ctx, first, req, harness.APIStream{})
			results <- result{req, run, err}
		}()
	}
	close(start)
	a, b := <-results, <-results
	if a.err != nil {
		a, b = b, a
	}
	if a.err != nil || !errors.Is(b.err, harness.ErrConversationBusy) || a.run.Status != harness.Queued || a.run.ConversationID != got.ConversationID {
		t.Fatal("expected exactly one pending turn", a.err, b.err)
	}
	if retry, err := s.RunAPIChat(ctx, first, a.in, harness.APIStream{}); err != nil || !reflect.DeepEqual(retry, a.run) {
		t.Fatal("pending conversation turn was not idempotent", err)
	}
	count(t, db, &model.Run{}, 4)
	count(t, db, &conv.PlazaChatConversation{}, 1)
	count(t, db, &msg.PlazaChatMessage{}, 1)

	// API sessions created before conversation support have a NULL ID.
	update := db.Model(&model.AgentSession{}).Where("run_id=?", got.RunID).UpdateColumn("conversation_id", nil)
	if update.Error != nil || update.RowsAffected != 1 {
		t.Fatal("failed to prepare a legacy session", update.Error)
	}
	legacy, err := s.APIResult(ctx, first, got.RunID)
	if err != nil || legacy.RunID != got.RunID || legacy.Status != harness.Succeeded || legacy.Answer != got.Answer {
		t.Fatal("could not read the pre-conversation result", err)
	}
}

func TestHarnessAPIPermissions(t *testing.T) {
	db := database(t)
	testHarnessAPIPermissions(t, db, db)
}

func testHarnessAPIPermissions(t *testing.T, db, workerDB *gorm.DB) {
	t.Helper()
	publish(t, db, owner, save(t, db, owner, setupTeam(t, db)))
	ctx := t.Context()
	s := agentService(t, db, nil)
	w := agentService(t, workerDB, func(llm.Request) (llm.Turn, error) {
		t.Error("unauthorized model call")
		return llm.Turn{}, nil
	})
	first, second := newAPIKey(t, db), newAPIKey(t, db)
	for _, scope := range []model.Scope{first, second} {
		if _, err := s.SubmitAPI(ctx, scope, "id", "question"); err != nil {
			t.Fatal(err)
		}
	}
	if err := apikey.Revoke(db, "10", "20", first.UserID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := apikey.Update(db, "10", "20", second.UserID, apikey.Input{
		Name: "read only", AppIDs: []string{"30"}, Scopes: []string{apikey.ScopeRunsRead}, Enabled: new(true), Revision: 1,
	}); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []model.Scope{first, second} {
		if _, err := s.SubmitAPI(ctx, scope, "id", "question"); !errors.Is(err, harness.ErrDenied) {
			t.Fatal("accepted replay after revoke", err)
		}
		if ok, err := worker(w, "revoked").Once(ctx); !ok || !errors.Is(err, harness.ErrDenied) {
			t.Fatal("worker did not recheck key", err)
		}
	}
	var failed int64
	if err := db.Model(&model.Run{}).Where("status=? AND error_code=?", harness.Failed, "access_denied").Count(&failed).Error; err != nil || failed != 2 {
		t.Fatal("revoked tasks were not terminated", err)
	}
	count(t, db, &model.Checkpoint{}, 0)
}

func TestHarnessAPISkills(t *testing.T) {
	t.Run("published", func(t *testing.T) {
		ctx, db, c := skillTeam(t)
		c.RootRole.SkillBindings = []skills.Binding{{SkillID: "1001", VersionID: "100101", Mode: skills.OnDemand}}
		publish(t, db, owner, save(t, db, owner, c))
		scope := newAPIKey(t, db)
		s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
			if len(req.History) == 0 {
				if !hasTool(req, "load_skill") || hasTool(req, "run_skill_script") {
					t.Error("incorrect skill tools")
				}
				return llm.Turn{Calls: []llm.Call{call("load", "load_skill", `{"skill_id":"1001"}`)}}, nil
			}
			if !strings.Contains(req.History[0].Results[0], "验收条件") {
				t.Error("missing pinned shared skill")
			}
			return llm.Turn{Text: "done"}, nil
		})
		v, err := s.SubmitAPI(ctx, scope, "skill", "question")
		if err != nil {
			t.Fatal(err)
		}
		runSkills(t, ctx, s, 3)
		if got, err := s.APIResult(ctx, scope, v.RunID); err != nil || got.Answer != "done" {
			t.Fatal("skill result", err)
		}
	})
	t.Run("mcp", testHarnessAPIMCP)
	t.Run("reference", func(t *testing.T) {
		db := database(t)
		c := team(setupTeam(t, db))
		target := model.Scope{WorkspaceID: "10", AppID: "31", UserID: "21"}
		child := initTeam(t, db, target)
		child.RootRole.Prompt = "published reviewer"
		child = save(t, db, target, child)
		publish(t, db, target, child)
		c.Roles[0] = cfg.Role{ID: "reviewer", Name: "reviewer", AppID: target.AppID, FollowLatest: true}
		publish(t, db, owner, save(t, db, owner, c))
		scope := newAPIKey(t, db)
		if _, err := apikey.AuthorizeRun(db, scope.UserID, scope.WorkspaceID, target.AppID); !errors.Is(err, apikey.ErrDenied) {
			t.Fatal("reference granted direct access", err)
		}
		s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
			switch req.System {
			case "published reviewer":
				return llm.Turn{Text: "reviewed"}, nil
			case "private prompt":
				if len(req.History) == 0 {
					return llm.Turn{Calls: []llm.Call{delegate("a", "reviewer", "review")}}, nil
				}
				return llm.Turn{Text: strings.Join(req.History[0].Results, "/")}, nil
			default:
				return llm.Turn{}, errors.New("referenced application changed during the run")
			}
		})
		run, err := s.SubmitAPI(t.Context(), scope, "reference", "question")
		if err != nil {
			t.Fatal(err)
		}
		child.RootRole.Prompt = "new version"
		child.RootRole.AllowSkillDrafts = true
		publish(t, db, target, save(t, db, target, child))
		for range 3 {
			runStep(t, worker(s, "api"))
		}
		if result, err := s.APIResult(t.Context(), scope, run.RunID); err != nil || result.Status != harness.Succeeded || result.Answer != "reviewed" {
			t.Fatal("missing pinned team result", err, result.Status)
		}
		if _, err := s.SubmitAPI(t.Context(), scope, "next", "question"); !errors.Is(err, harness.ErrAPISkillDrafts) {
			t.Fatal("referenced team bypassed API restrictions", err)
		}
		count(t, db, &model.Run{}, 1)
	})
	for kind, want := range map[string]error{"draft": harness.ErrAPISkillDrafts, "script": harness.ErrAPISkillScript} {
		t.Run(kind, func(t *testing.T) {
			_, db, c := skillTeam(t)
			c = team(c)
			if kind == "draft" {
				c.RootRole.AllowSkillDrafts = true
			} else {
				row := publishedSkill(t, db, "workspace")
				c.Roles[0].SkillBindings = []skills.Binding{{SkillID: row.ID, FollowLatest: true}}
			}
			publish(t, db, owner, save(t, db, owner, c))
			scope := newAPIKey(t, db)
			s := agentService(t, db, nil)
			if _, err := s.SubmitAPI(t.Context(), scope, "invalid", "question"); !errors.Is(err, want) || !errors.Is(err, harness.ErrAPIUnsupported) {
				t.Fatal("expected an unsupported configuration error for", kind, err)
			}
			count(t, db, &model.Run{}, 0)
			count(t, db, &model.Outbox{}, 0)
		})
	}
}
