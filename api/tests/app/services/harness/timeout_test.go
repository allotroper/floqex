package harness_test

import (
	"context"
	"errors"
	"testing"
	"time"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"gorm.io/gorm"
)

// Existing snapshots have no timeout field. Both the root and an independently
// delegated role must accept the worker's cancellation without adding a deadline.
func TestAgentUnlimitedByDefault(t *testing.T) {
	db := database(t)
	publish(t, db, owner, save(t, db, owner, team(setupTeam(t, db))))
	s, err := harness.NewStreamingAgentService(db, func(ctx context.Context, _ *gorm.DB, req llm.Request, emit, _ func(string) error) (llm.Turn, error) {
		if _, limited := ctx.Deadline(); limited {
			t.Error("unconfigured agent imposed a model deadline")
		}
		if req.System != "sub" && len(req.History) == 0 {
			return llm.Turn{Calls: []llm.Call{delegate("a", "reviewer", "check")}}, nil
		}
		return llm.Turn{Text: "ok"}, emit("ok")
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.SubmitAgent(t.Context(), member, model.OriginPlaza, harness.Submission{RequestID: "unlimited", Query: "start"})
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		runStep(t, worker(s, "default"))
	}
	if got := snapshot(t, s, member, v.RunID); got.Status != harness.Succeeded || got.Answer != "ok" {
		t.Fatal(got.Status, got.ErrorCode)
	}
}

// A configured deadline belongs to the current model round. It must survive
// queueing and later edits, and clear unfinished text when it expires.
func TestAgentRoleTimeout(t *testing.T) {
	db := database(t)
	c := team(setupTeam(t, db))
	c.RootRole.TimeoutSeconds = 723
	c.Roles[0].TimeoutSeconds = 1
	c = save(t, db, owner, c)
	s, err := harness.NewStreamingAgentService(db, func(ctx context.Context, _ *gorm.DB, req llm.Request, emit, _ func(string) error) (llm.Turn, error) {
		if req.System != "sub" {
			checkDeadline(t, ctx, 723)
			return llm.Turn{Calls: []llm.Call{delegate("a", "reviewer", "check")}}, nil
		}
		checkDeadline(t, ctx, 1)
		if err := emit("unfinished"); err != nil {
			return llm.Turn{}, err
		}
		select {
		case <-ctx.Done():
			// Even a late successful return must fail after expiry.
			return llm.Turn{Text: "unfinished"}, nil
		case <-time.After(4 * time.Second):
			return llm.Turn{}, errors.New("child timeout not enforced")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	v := debug(t, s, c)
	c.Roles[0].TimeoutSeconds = 0
	save(t, db, owner, c)
	runStep(t, worker(s, "first"))
	if ok, err := worker(s, "second").Once(t.Context()); !ok || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("expected deadline on required child", ok, err)
	}
	v = snapshot(t, s, owner, v.RunID)
	if v.Status != harness.Failed || v.ErrorCode != "timeout" || v.Answer != "" || len(v.Steps) != 2 || v.Steps[1].Text != "" {
		t.Fatal("incomplete result was accepted or misclassified", v.Status, v.ErrorCode)
	}
	count(t, db, &model.Checkpoint{}, 1)
}

func checkDeadline(t *testing.T, ctx context.Context, seconds int64) {
	t.Helper()
	deadline, limited := ctx.Deadline()
	if seconds == 0 {
		if limited {
			t.Error("unexpected inherited deadline")
		}
		return
	}
	want := time.Duration(seconds) * time.Second
	if left := time.Until(deadline); !limited || left <= want-time.Second || left > want {
		t.Errorf("expected %v timeout, remaining %v, limited=%v", want, left, limited)
	}
}

func TestAgentTimeoutSources(t *testing.T) {
	db := database(t)
	c := team(setupTeam(t, db))
	c.RootRole.AllowTemporary = true
	c.RootRole.TimeoutSeconds = 620
	c.Limits.MaxChildren = 5
	target := model.Scope{WorkspaceID: "10", AppID: "31", UserID: "21"}
	child := initTeam(t, db, target)
	child.RootRole.Prompt = "published"
	child.RootRole.TimeoutSeconds = 150
	publish(t, db, target, save(t, db, target, child))
	for id, sec := range map[string]int64{"inherit": 0, "shorter": 60, "longer": 300} {
		c.Roles = append(c.Roles, cfg.Role{ID: id, Name: id, AppID: target.AppID, TimeoutSeconds: sec})
		c.Delegations = append(c.Delegations, cfg.Delegation{From: "root", To: id})
	}
	c = save(t, db, owner, c)
	s, err := harness.NewAgentService(db, func(ctx context.Context, _ *gorm.DB, req llm.Request) (llm.Turn, error) {
		switch req.System {
		case "private prompt":
			checkDeadline(t, ctx, 620)
			if len(req.History) == 0 {
				return llm.Turn{Calls: []llm.Call{
					delegate("local", "reviewer", "local"),
					delegate("a", "inherit", "inherit"),
					delegate("b", "shorter", "shorter"),
					delegate("c", "longer", "longer"),
					call("temp", "create_assistant", `{"name":"temp","prompt":"temporary","task":"task"}`),
				}}, nil
			}
		case "sub":
			checkDeadline(t, ctx, 0)
		case "temporary":
			checkDeadline(t, ctx, 620)
		case "published":
			checkDeadline(t, ctx, map[string]int64{"inherit": 150, "shorter": 60, "longer": 150}[req.Query])
		default:
			return llm.Turn{}, errors.New("unknown role")
		}
		return llm.Turn{Text: "ok"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	v := debug(t, s, c)
	for range 7 {
		runStep(t, worker(s, "roles"))
	}
	if got := snapshot(t, s, owner, v.RunID); got.Status != harness.Succeeded || len(got.Steps) != 7 {
		t.Fatal(got.Status, got.ErrorCode)
	}
}

func TestAgentUnlimitedRevocation(t *testing.T) {
	db := database(t)
	c := team(setupTeam(t, db))
	target := model.Scope{WorkspaceID: "10", AppID: "31", UserID: "21"}
	publish(t, db, target, save(t, db, target, initTeam(t, db, target)))
	c.Roles[0].Prompt = ""
	c.Roles[0].AppID = target.AppID
	c = save(t, db, owner, c)
	started := make(chan struct{})
	s, err := harness.NewAgentService(db, func(ctx context.Context, _ *gorm.DB, req llm.Request) (llm.Turn, error) {
		if req.Query != "waiting" {
			return llm.Turn{Calls: []llm.Call{delegate("a", "reviewer", "waiting")}}, nil
		}
		close(started)
		<-ctx.Done()
		return llm.Turn{}, ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	v := debug(t, s, c)
	runStep(t, worker(s, "root"))
	done := startTurn(t, s)
	select {
	case <-started:
	case err := <-done:
		t.Fatal("referenced role did not start", err)
	}
	if err := db.Exec("UPDATE core_app_releases SET enabled=false WHERE app_id=?", target.AppID).Error; err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, harness.ErrDenied) {
			t.Fatal("expected revoked access", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("revocation failed to cancel a silent generation")
	}
	if got := snapshot(t, s, owner, v.RunID); got.Status != harness.Failed || got.ErrorCode != "access_denied" {
		t.Fatal(got.Status, got.ErrorCode)
	}
}
