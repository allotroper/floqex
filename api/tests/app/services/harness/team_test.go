package harness_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"gorm.io/gorm"
)

func team(c cfg.Config) cfg.Config {
	c.Roles = []cfg.Role{{ID: "reviewer", Name: "评审员", Prompt: "sub", Required: true, Tools: []string{}}}
	c.Delegations = []cfg.Delegation{{From: "root", To: "reviewer"}}
	return c
}
func TestAgentParallelJoin(t *testing.T) {
	db := database(t)
	testAgentParallelJoin(t, db, db)
}
func testAgentParallelJoin(t *testing.T, db, other *gorm.DB) {
	t.Helper()
	c := save(t, db, owner, team(setupTeam(t, db)))
	started, release := make(chan struct{}), make(chan struct{})
	gen := func(req llm.Request) (llm.Turn, error) {
		if req.System == "sub" {
			if len(req.History) != 0 || strings.Contains(req.Query, "confidential") {
				t.Error("shared context without grant")
			}
			if req.Query == "A" {
				close(started)
				<-release
			}
			return llm.Turn{Text: "result " + req.Query}, nil
		}
		if len(req.History) == 0 {
			return llm.Turn{Calls: []llm.Call{delegate("a", "reviewer", "A"), delegate("b", "reviewer", "B")}}, nil
		}
		if len(req.History) != 1 || strings.Join(req.History[0].Results, ",") != "result A,result B" {
			t.Error("misordered or incomplete results")
		}
		return llm.Turn{Text: "combined"}, nil
	}
	s := agentService(t, db, gen)
	v := debug(t, s, c)
	runStep(t, worker(s, "parent"))
	ctx := t.Context()
	done := make(chan error, 1)
	go func() { _, err := worker(s, "one").Once(ctx); done <- err }()
	select {
	case <-started:
	case err := <-done:
		t.Fatal(err)
	case <-time.After(5 * time.Second):
		t.Fatal("worker stalled")
	}
	second := worker(agentService(t, other, gen), "two")
	runStep(t, second)
	if ok, err := second.Once(ctx); err != nil || ok {
		t.Error("premature join", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	runStep(t, second)
	v = snapshot(t, s, owner, v.RunID)
	if v.Status != harness.Succeeded || v.Answer != "combined" || len(v.Steps) != 4 || v.Steps[1].TaskID == v.Steps[2].TaskID || v.Steps[1].ParentID != "root" {
		t.Fatalf("bad join %+v", v)
	}
}

func TestAgentSources(t *testing.T) {
	db := database(t)
	c := setupTeam(t, db)
	target := model.Scope{WorkspaceID: "10", AppID: "31", UserID: "21"}
	child := initTeam(t, db, target)
	child.RootRole.Prompt = "published-v1"
	child = save(t, db, target, child)
	publish(t, db, target, child)
	c.RootRole.AllowTemporary = true
	c.Roles = []cfg.Role{{ID: "review", Name: "复核", Required: true, AppID: target.AppID}}
	c.Delegations = []cfg.Delegation{{From: "root", To: "review"}}
	c = save(t, db, owner, c)
	child.RootRole.Prompt = "published-v2"
	child = save(t, db, target, child)
	publish(t, db, target, child)
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		switch req.System {
		case "published-v1":
			return llm.Turn{Text: "old version"}, nil
		case "check":
			if len(req.Tools) != 0 || req.Query != "inputs" {
				t.Error("temp inherited tools or history")
			}
			return llm.Turn{Text: "temporary"}, nil
		case "private prompt":
			if len(req.History) == 0 {
				return llm.Turn{Calls: []llm.Call{delegate("r", "review", "check"), call("tmp", "create_assistant", `{"name":"tester","prompt":"check","task":"inputs"}`)}}, nil
			}
			return llm.Turn{Text: strings.Join(req.History[0].Results, "/")}, nil
		default:
			return llm.Turn{}, errors.New("unpinned version")
		}
	})
	v := debug(t, s, c)
	for range 4 {
		runStep(t, worker(s, "single-slot"))
	}
	v = snapshot(t, s, owner, v.RunID)
	if v.Answer != "old version/temporary" {
		t.Fatal("sources", v.Status, v.ErrorCode)
	}
	if d, err := cfg.Get(db, owner); err != nil || len(d.Roles) != 1 {
		t.Fatal("temporary role mutated draft")
	}
	v, err := s.SubmitAgent(t.Context(), owner, model.OriginDebug, harness.Submission{RequestID: "new", DraftRevision: c.Revision, Query: "check"})
	if err != nil {
		t.Fatal(err)
	}
	runStep(t, worker(s, "once"))
	if err = db.Exec("UPDATE core_app_releases SET enabled=false WHERE app_id=31").Error; err != nil {
		t.Fatal(err)
	}
	if _, err = worker(s, "after-revoke").Once(t.Context()); !errors.Is(err, harness.ErrDenied) {
		t.Fatal("revoked release ran", err)
	}
	if v = snapshot(t, s, owner, v.RunID); v.Status != harness.Failed || v.ErrorCode != "access_denied" {
		t.Fatal("revocation", v.Status)
	}
}

func TestAgentPolicy(t *testing.T) {
	t.Run("legacy-turn", func(t *testing.T) {
		db := database(t)
		s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
			if len(req.Tools) != 0 || req.Query != "confidential" {
				t.Error("legacy permissions or incorrect query after recovery")
			}
			return llm.Turn{Text: "resumed"}, nil
		})
		id := legacyStep(t, db, s, "agent.turn", `{"task":"root","slot":-1}`, `[]`)
		runStep(t, worker(s, "replacement"))
		if v := snapshot(t, s, owner, id); v.Status != harness.Succeeded || v.Answer != "resumed" {
			t.Fatal("legacy model step not resumed", v.Status, v.ErrorCode)
		}
		count(t, db, &model.Checkpoint{}, 1)
	})
	t.Run("legacy-pending-quote", func(t *testing.T) {
		db := database(t)
		const history = `[{"calls":[{"id":"q","name":"quote","arguments":{"monthly_fee":100,"quantity":3,"months":12}}],"results":[""]}]`
		s := agentService(t, db, func(llm.Request) (llm.Turn, error) {
			t.Error("retired tool dispatched to model")
			return llm.Turn{}, nil
		})
		id := legacyStep(t, db, s, "agent.quote", `{"task":"root","slot":0}`, history)
		if ok, err := worker(s, "replacement").Once(t.Context()); !ok || err == nil {
			t.Fatal("retired step was not rejected", ok, err)
		}
		v := snapshot(t, s, owner, id)
		if v.Status != harness.Failed || v.ErrorCode != "invalid_action" || v.Answer != "" ||
			len(v.Steps) != 1 || v.Steps[0].Status != harness.Failed {
			t.Fatal("retired step left a result or scheduled more work", v.Status, v.ErrorCode)
		}
		var op model.Operation
		if err := db.Take(&op).Error; err != nil || op.Status != harness.Failed || op.Receipt != "" {
			t.Fatal("unexpected retired tool receipt", op.Status, err)
		}
		count(t, db, &model.Checkpoint{}, 0)
	})
	for _, tc := range []struct {
		name, policy, code string
		optional           bool
	}{
		{"unknown", "required", "invalid_action", false},
		{"shell", "best_effort", "invalid_action", false},
		{"quote", "best_effort", "invalid_action", false},
		{"temporary", "required", "invalid_action", false},
		{"budget", "required", "budget_exceeded", false},
		{"required", "required", "model_error", false},
		{"optional", "required", "", true},
		{"continue", "best_effort", "", false},
		{"stop", "fail_fast", "model_error", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := database(t)
			c := team(setupTeam(t, db))
			c.Roles[0].Required = !tc.optional
			c.FailurePolicy = tc.policy
			if tc.name == "budget" {
				c.Limits.MaxChildren = 1
			}
			c = save(t, db, owner, c)
			s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
				if req.System == "sub" {
					if req.Query == "first" {
						return llm.Turn{}, errors.New("sensitive provider message")
					}
					return llm.Turn{Text: "ok"}, nil
				}
				if len(req.History) > 0 {
					return llm.Turn{Text: "summary"}, nil
				}
				calls := []llm.Call{delegate("c1", "reviewer", "first"), delegate("c2", "reviewer", "second")}
				switch tc.name {
				case "unknown":
					calls[1] = delegate("c2", "unlisted", "second")
				case "shell":
					calls[1] = call("c2", "sandbox.python", `{"code":"blocked"}`)
				case "quote":
					calls[1] = call("c2", "quote", `{"monthly_fee":100,"quantity":3,"months":12}`)
				case "temporary":
					calls[1] = call("c2", "create_assistant", `{"name":"x","task":"x","prompt":"x"}`)
				}
				return llm.Turn{Calls: calls}, nil
			})
			v := debug(t, s, c)
			for range 6 {
				ok, _ := worker(s, "one").Once(t.Context())
				if !ok {
					break
				}
			}
			v = snapshot(t, s, owner, v.RunID)
			if tc.code != "" {
				if v.Status != harness.Failed || v.ErrorCode != tc.code || v.Answer != "" {
					t.Fatal("wrong failure", v.Status, v.ErrorCode)
				}
				if tc.code != "model_error" && len(v.Steps) != 1 {
					t.Fatal("partial dispatch before authorization")
				}
			} else if v.Status != harness.Succeeded || !strings.Contains(v.Answer, "评审员") {
				t.Fatal("partial delivery not marked", v.Status, v.ErrorCode)
			}
		})
	}
}

// Recreate the pre-removal fields in the persisted session and the queued
// step. No current draft is granted an obsolete tool.
func legacyStep(t *testing.T, db *gorm.DB, s *harness.Service, kind, input, history string) string {
	t.Helper()
	c := save(t, db, owner, setupTeam(t, db))
	v := debug(t, s, c)
	if res := db.Exec(`UPDATE harness_sessions
		SET state = json_set(state, '$.Config.root_role.tools', json('["quote"]'), '$.Tasks.root.History', json(?))
		WHERE run_id = ?`, history, v.RunID); res.Error != nil || res.RowsAffected != 1 {
		t.Fatal("restore legacy session", res.Error)
	}
	if res := db.Model(&model.Step{}).Where("run_id = ?", v.RunID).
		Updates(map[string]any{"kind": kind, "input": input}); res.Error != nil || res.RowsAffected != 1 {
		t.Fatal("restore legacy step", res.Error)
	}
	return v.RunID
}

func TestAgentNestedJoin(t *testing.T) {
	db := database(t)
	c := team(setupTeam(t, db))
	c.FailurePolicy = "best_effort"
	c.Roles = append(c.Roles, cfg.Role{ID: "compare", Name: "资料对照", Prompt: "compare", Tools: []string{}})
	c.Delegations = append(c.Delegations, cfg.Delegation{From: "reviewer", To: "compare"})
	c = save(t, db, owner, c)
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		if req.System == "compare" {
			return llm.Turn{}, errors.New("offline")
		}
		if req.Query == "A" {
			return llm.Turn{Calls: []llm.Call{delegate("a", "compare", "A1")}}, nil
		}
		if req.Query == "B" {
			return llm.Turn{Text: "available B"}, nil
		}
		if len(req.History) == 0 {
			return llm.Turn{Calls: []llm.Call{delegate("a", "reviewer", "A"), delegate("b", "reviewer", "B")}}, nil
		}
		if req.History[0].Results[1] != "available B" {
			t.Error("lost branch B")
		}
		return llm.Turn{Text: "summary"}, nil
	})
	v := debug(t, s, c)
	for range 6 {
		if ok, _ := worker(s, "single").Once(t.Context()); !ok {
			break
		}
	}
	v = snapshot(t, s, owner, v.RunID)
	if v.Status != harness.Succeeded || !strings.Contains(v.Answer, "资料对照") {
		t.Fatal("independent branch discarded", v.Status, v.ErrorCode)
	}
}

func TestAgentLimitsAndRecovery(t *testing.T) {
	t.Run("invalid-checkpoint", func(t *testing.T) {
		db := database(t)
		c := save(t, db, owner, setupTeam(t, db))
		s := agentService(t, db, func(req llm.Request) (llm.Turn, error) { t.Fatal("dispatched corrupt state"); return llm.Turn{}, nil })
		v := debug(t, s, c)
		if err := db.Model(&model.AgentSession{}).Where("run_id=?", v.RunID).Update("state", "{}").Error; err != nil {
			t.Fatal(err)
		}
		if _, err := worker(s, "first").Once(t.Context()); !errors.Is(err, harness.ErrCheckpoint) {
			t.Fatal(err)
		}
		v = snapshot(t, s, owner, v.RunID)
		if v.Status != harness.Failed || v.ErrorCode != "invalid_checkpoint" {
			t.Fatal("terminal state unreadable", v.Status)
		}
	})
	t.Run("concurrent-limit", func(t *testing.T) {
		db := database(t)
		c := team(setupTeam(t, db))
		c.Limits.MaxChildren = 6
		c = save(t, db, owner, c)
		start := make(chan struct{}, 6)
		release := make(chan struct{})
		defer func() {
			select {
			case <-release:
			default:
				close(release)
			}
		}()
		s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
			if req.System == "sub" {
				start <- struct{}{}
				<-release
				return llm.Turn{Text: "ok"}, nil
			}
			if len(req.History) > 0 {
				return llm.Turn{Text: "all"}, nil
			}
			var calls []llm.Call
			for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
				calls = append(calls, delegate(id, "reviewer", id))
			}
			return llm.Turn{Calls: calls}, nil
		})
		v := debug(t, s, c)
		ctx := t.Context()
		runStep(t, worker(s, "first"))
		done := make(chan error, 5)
		for _, id := range []string{"a", "b", "c", "d", "e"} {
			go func() { _, err := worker(s, id).Once(ctx); done <- err }()
			select {
			case <-start:
			case err := <-done:
				t.Fatal(err)
			case <-time.After(4 * time.Second):
				t.Fatal("no dispatch")
			}
		}
		// A sixth claim must not enter the generator while five leases are active.
		blocked := make(chan bool, 1)
		go func() { ok, err := worker(s, "sixth").Once(ctx); blocked <- !ok && err == nil }()
		select {
		case ok := <-blocked:
			if !ok {
				t.Error("sixth accepted")
			}
		case <-start:
			t.Error("sixth call exceeded budget")
		case <-time.After(4 * time.Second):
			t.Error("claim stalled")
		}
		close(release)
		for range 5 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		runStep(t, worker(s, "sixth"))
		runStep(t, worker(s, "join"))
		if v = snapshot(t, s, owner, v.RunID); v.Status != harness.Succeeded || v.Answer != "all" {
			t.Fatal(v.Status)
		}
	})
}
