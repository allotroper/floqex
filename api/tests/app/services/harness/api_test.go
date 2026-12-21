package harness_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/external"
	model "github.com/allotroper/floqex/api/app/models/harness"
	conv "github.com/allotroper/floqex/api/app/models/plaza_chat_conversation"
	msg "github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/app/services/mcp"
	"github.com/allotroper/floqex/api/app/services/skills"
	dbglobal "github.com/allotroper/floqex/api/library/database"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func issueAPIKey(t *testing.T, db *gorm.DB, scopes ...string) (apikey.View, string) {
	t.Helper()
	if err := db.Exec("INSERT INTO workspaces(id,name,type) VALUES (10,'test','team') ON CONFLICT DO NOTHING").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE workspace_has_users SET role='owner' WHERE id=1").Error; err != nil {
		t.Fatal(err)
	}
	key, token, err := apikey.Create(db, owner.WorkspaceID, owner.UserID, apikey.Input{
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

func TestHarnessAPIHTTP(t *testing.T) {
	db := database(t)
	previous := dbglobal.DB
	dbglobal.DB = db
	t.Cleanup(func() { dbglobal.DB = previous })
	publish(t, db, owner, save(t, db, owner, setupTeam(t, db)))
	key, token := issueAPIKey(t, db, apikey.ScopeRun)
	_, other := issueAPIKey(t, db, apikey.ScopeRunsRead)
	router := gin.New()
	external.RegisterAgents(router.Group("/v1"))
	const path = "/v1/external/agents/30/runs"
	request := func(method, url, secret, body string, want int) harness.APIResult {
		t.Helper()
		req := httptest.NewRequest(method, url, strings.NewReader(body))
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
		if want >= 400 {
			return harness.APIResult{}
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
		return response.Data
	}
	const body = `{"query":"private question","request_id":"once"}`
	request(http.MethodPost, path, token, `{"query":"question","personal_skills":[]}`, http.StatusBadRequest)
	request(http.MethodPost, path, token, `{"query":"question","conversation_id":"123"}`, http.StatusUnprocessableEntity)
	v := request(http.MethodPost, path, token, body, http.StatusAccepted)
	if v.Status != harness.Queued {
		t.Fatal("new run not queued")
	}
	request(http.MethodPost, path, token, `{"query":"changed","request_id":"once"}`, http.StatusConflict)
	s := agentService(t, db, func(llm.Request) (llm.Turn, error) {
		return llm.Turn{Text: "<think>private reasoning</think>final answer"}, nil
	})
	runStep(t, worker(s, "http"))
	replay := request(http.MethodPost, path, token, body, http.StatusAccepted)
	if replay.RunID != v.RunID || replay.Status != harness.Succeeded || replay.Answer != "" {
		t.Fatal("invalid replay response")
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
	got := request(http.MethodGet, url, token, "", http.StatusOK)
	if got.RunID != v.RunID || got.Status != harness.Succeeded || got.Answer != "final answer" {
		t.Fatal("missing final answer")
	}
	count(t, db, &model.Run{}, 1)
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
	for _, kind := range []string{"draft", "mcp", "script", "reference"} {
		t.Run(kind, func(t *testing.T) {
			var db *gorm.DB
			var c cfg.Config
			if kind == "mcp" {
				db = database(t)
				f := newTools(t, db)
				c = team(f.config)
				c.Roles[0].MCPBindings = []mcp.Binding{f.bindings["save_draft"]}
			} else {
				_, db, c = skillTeam(t)
				c = team(c)
				switch kind {
				case "draft":
					c.RootRole.AllowSkillDrafts = true
				case "script":
					row := publishedSkill(t, db, "workspace")
					c.Roles[0].SkillBindings = []skills.Binding{{SkillID: row.ID, FollowLatest: true}}
				case "reference":
					target := model.Scope{WorkspaceID: "10", AppID: "31", UserID: "21"}
					publish(t, db, target, save(t, db, target, initTeam(t, db, target)))
					c.Roles[0] = cfg.Role{ID: "reviewer", Name: "reviewer", AppID: target.AppID, FollowLatest: true}
				}
			}
			publish(t, db, owner, save(t, db, owner, c))
			scope := newAPIKey(t, db)
			s := agentService(t, db, nil)
			if _, err := s.SubmitAPI(t.Context(), scope, "invalid", "question"); !errors.Is(err, harness.ErrAPIUnsupported) {
				t.Fatal("unsupported configuration accepted", err)
			}
			count(t, db, &model.Run{}, 0)
			count(t, db, &model.Outbox{}, 0)
		})
	}
}
