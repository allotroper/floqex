package harness_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	model "github.com/allotroper/floqex/api/app/models/harness"
	msg "github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"gorm.io/gorm"
)

const wfGraph = `{"workflow":{"graph":{"nodes":[
 {"id":"aabbccdd","slug":"start","inputs":{"data":[{"name":"flag","type":"bool","required":false}]}},
 {"id":"bbbbbbbb","slug":"output_message","inputs":{"data":[{"name":"output","value":%q}]},
 "return_fields":[{"source":"constant","type":"bool","name":"passed","value":%t},{"source":"constant","type":"string","name":"why","value":"缺少条款"}]}
 ],"edges":[{"from_node_id":"aabbccdd","to_node_id":"bbbbbbbb"}]}}}`

func workflowSQL(t *testing.T, db *gorm.DB, q string, args ...any) {
	t.Helper()
	if err := db.Exec(q, args...).Error; err != nil {
		t.Fatal(err)
	}
}

func workflowFixture(t *testing.T, db *gorm.DB) cfg.Config {
	t.Helper()
	c := setupTeam(t, db)
	workflowSQL(t, db, "INSERT INTO core_apps(id,workspace_id,user_id,mode,name) VALUES(50,10,20,'workflow','核对')")
	for i, body := range []string{"A {{aabbccdd.text}}", "B {{aabbccdd.text}}", "{{aabbccdd.flag}}", "审核结果"} {
		workflowSQL(t, db, "INSERT INTO core_app_versions(id,workspace_id,app_id,mode,snapshot,draft_revision) VALUES(?,10,50,'workflow',?,?)", 60+i, fmt.Sprintf(wfGraph, body, i != 3), 1+i)
	}
	workflowSQL(t, db, "INSERT INTO core_app_releases(id,workspace_id,app_id,mode,version_id,enabled) VALUES(70,10,50,'workflow',60,true)")
	return c
}

func bindWorkflow(id, mode, version string) cfg.WorkflowBinding {
	b := cfg.WorkflowBinding{ID: id, Mode: mode, AppID: "50", VersionID: version}
	if mode == "review" || mode == "validate" {
		b.PassedField = "passed"
		b.ReasonField = "why"
	}
	return b
}

func TestHarnessWorkflowDirect(t *testing.T) {
	for _, reuse := range []bool{false, true} {
		t.Run(fmt.Sprint(reuse), func(t *testing.T) {
			db := database(t)
			c := workflowFixture(t, db)
			c.Workflows.Pre = []cfg.WorkflowBinding{bindWorkflow("first", "reference", "60")}
			c.Workflows.Pre[0].PublicID = new("lookup")
			c.RootRole.Workflows.Pre = []cfg.WorkflowBinding{bindWorkflow("guard", "validate", "61")}
			c.Workflows.Manual = []cfg.WorkflowBinding{bindWorkflow("menu", "direct", "60")}
			manualNode := "manual_lookup"
			if reuse {
				c.Workflows.Manual[0].ReuseFrom = "first"
				c.Workflows.Manual[0].SourceBindingID = "first"
				manualNode = "lookup"
			} else {
				c.Workflows.Manual[0].PublicID = new(manualNode)
			}
			c.RootRole.Workflows.Post = []cfg.WorkflowBinding{bindWorkflow("add", "append", "61")}
			c.Workflows.Post = []cfg.WorkflowBinding{bindWorkflow("review", "review", "60")}
			publish(t, db, owner, save(t, db, owner, c))
			s := agentService(t, db, func(llm.Request) (llm.Turn, error) { t.Error("model called in direct mode"); return llm.Turn{}, nil })
			in := harness.Submission{RequestID: "manual", Query: "contract", Workflow: &cfg.WorkflowChoice{BindingID: "menu"}}
			for _, bad := range []*cfg.WorkflowChoice{{BindingID: "guard"}, {BindingID: "menu", Mode: "agent"}, {BindingID: "menu", Inputs: map[string]any{"flag": true}}} {
				tampered := in
				tampered.Workflow = bad
				if _, err := s.SubmitAgent(t.Context(), member, model.OriginPlaza, tampered); err == nil {
					t.Fatal("accepted forged workflow")
				}
			}
			v, err := s.SubmitAgent(t.Context(), member, model.OriginPlaza, in)
			if err != nil {
				t.Fatal(err)
			}
			nodeIDs := []string{"lookup", "guard", manualNode, "add", "review"}
			for i, phase := range []string{"harness_pre", "role_pre", "manual", "role_post", "harness_post"} {
				current := snapshot(t, s, member, v.RunID)
				step := current.Steps[i]
				if step.Workflow == nil || step.Workflow.Phase != phase || current.Answer != "" || step.Text != "" ||
					step.NodeID != nodeIDs[i] || !step.IsMainRole || step.NodeRoleID != "" {
					t.Fatalf("unexpected intermediate state %+v", current)
				}
				runStep(t, worker(s, "manual"))
			}
			replay, err := s.SubmitAgent(t.Context(), member, model.OriginPlaza, in)
			if err != nil || replay.RunID != v.RunID || replay.Answer != "A contract\n\nB A contract" || replay.Steps[2].Workflow.Reused != reuse || replay.Steps[2].Workflow.DurationMS == nil {
				t.Fatalf("invalid result: %+v %v", replay, err)
			}
			in.Workflow.Mode = "agent"
			if _, err = s.SubmitAgent(t.Context(), member, model.OriginPlaza, in); !errors.Is(err, harness.ErrConflict) {
				t.Fatal("choice not part of request digest", err)
			}
			count(t, db, &msg.PlazaChatMessage{}, 2)
			count(t, db, &model.Checkpoint{}, 5)
		})
	}
}

func TestHarnessWorkflowGate(t *testing.T) {
	db := database(t)
	c := workflowFixture(t, db)
	c.Workflows.Post = []cfg.WorkflowBinding{bindWorkflow("gate", "review", "63")}
	publish(t, db, owner, save(t, db, owner, c))
	const secret = "NEVER-PUBLISH-DRAFT"
	started, finish := make(chan struct{}), make(chan struct{})
	s, err := harness.NewStreamingAgentService(db, func(ctx context.Context, db *gorm.DB, r llm.Request, text, think func(string) error) (llm.Turn, error) {
		if err := text(secret); err != nil {
			return llm.Turn{}, err
		}
		if err := think(secret); err != nil {
			return llm.Turn{}, err
		}
		close(started)
		select {
		case <-ctx.Done():
			return llm.Turn{}, ctx.Err()
		case <-finish:
		}
		return llm.Turn{Text: secret}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.SubmitAgent(t.Context(), member, model.OriginPlaza, harness.Submission{RequestID: "audit", Query: "question", FailurePolicy: "best_effort"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := worker(s, "audit").Once(t.Context()); done <- err }()
	select {
	case <-started:
	case err := <-done:
		t.Fatal(err)
	case <-time.After(3 * time.Second):
		t.Fatal("missing model call")
	}
	inspect := func() harness.RunView {
		t.Helper()
		v := snapshot(t, s, member, view.RunID)
		raw, _ := json.Marshal(v)
		if !v.PreviewsHidden || v.Answer != "" || strings.Contains(string(raw), secret) {
			t.Fatal("unreviewed text in snapshot")
		}
		return v
	}
	partial := inspect()
	time.Sleep(180 * time.Millisecond)
	deltas, _, err := s.Preview(t.Context(), member, partial)
	close(finish)
	if err != nil || len(deltas) != 0 {
		t.Fatal("draft preview leaked", err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	inspect()
	runStep(t, worker(s, "audit"))
	final := inspect()
	if final.Status != harness.Failed || final.ErrorCode != "workflow_rejected" || final.WorkflowReason != "缺少条款" || !final.Steps[1].Workflow.Rejected {
		t.Fatalf("review result %+v", final)
	}
	count(t, db, &msg.PlazaChatMessage{}, 1)
}

func TestHarnessWorkflowRoles(t *testing.T) {
	db := database(t)
	testWorkflowRoles(t, db, db)
}
func testWorkflowRoles(t *testing.T, db, other *gorm.DB) {
	t.Helper()
	started := make(chan struct{})
	release := make(chan struct{})
	defer func() {
		if release != nil {
			close(release)
		}
	}()
	c := team(workflowFixture(t, db))
	c.Limits.MaxSteps = 32
	role := &c.Roles[0]
	role.Workflows.Pre = []cfg.WorkflowBinding{bindWorkflow("prep", "replace", "60")}
	role.Workflows.Post = []cfg.WorkflowBinding{bindWorkflow("final", "replace", "61")}
	tool := bindWorkflow("search", "tool", "62")
	tool.PublicID = new("find")
	tool.RoleIDs = []string{"reviewer"}
	tool.Inputs = map[string]cfg.WorkflowInput{"flag": {Source: "argument"}}
	c.Workflows.Tools = []cfg.WorkflowBinding{tool}
	c = save(t, db, owner, c)
	gen := func(req llm.Request) (llm.Turn, error) {
		if req.System == "sub" {
			if len(req.Tools) != 1 || !strings.HasPrefix(req.Tools[0].Name, "wf_") || !strings.Contains(string(req.Tools[0].Schema), "boolean") {
				t.Errorf("tool schema %+v", req.Tools)
				return llm.Turn{}, errors.New("missing tool")
			}
			if req.Query == "A one" && len(req.History) == 0 {
				close(started)
				select {
				case <-release:
				case <-t.Context().Done():
					return llm.Turn{}, t.Context().Err()
				}
			}
			if len(req.History) < 2 {
				return llm.Turn{Calls: []llm.Call{call(fmt.Sprint(len(req.History)), req.Tools[0].Name, `{"flag":false}`)}}, nil
			}
			if !strings.Contains(req.History[1].Results[0], "false") {
				t.Error("false dropped from tool")
			}
			return llm.Turn{Text: "child " + req.Query}, nil
		}
		if len(req.Tools) != 1 || req.Tools[0].Name != "delegate" {
			t.Error("root inherited tool")
		}
		if len(req.History) == 0 {
			return llm.Turn{Calls: []llm.Call{delegate("a", "reviewer", "one"), delegate("b", "reviewer", "two")}}, nil
		}
		return llm.Turn{Text: strings.Join(req.History[0].Results, "|")}, nil
	}
	s := agentService(t, db, gen)
	v := debug(t, s, c)
	// Start both assignments and hold the first role's model call. The
	// second child must finish all three turns and its postprocessor before
	// the first child even sees the result of its first tool call.
	for range 3 {
		runStep(t, worker(s, "setup"))
	}
	done := make(chan error, 1)
	go func() { _, err := worker(s, "first").Once(t.Context()); done <- err }()
	select {
	case <-started:
	case err := <-done:
		t.Fatal(err)
	case <-time.After(4 * time.Second):
		t.Fatal("first role stalled")
	}
	second := worker(agentService(t, other, gen), "second")
	for range 6 {
		runStep(t, second)
	}
	if ok, err := second.Once(t.Context()); ok || err != nil {
		t.Fatal("joined before first child completed", err)
	}
	close(release)
	if err := <-done; err != nil {
		release = nil
		t.Fatal(err)
	}
	release = nil
	for range 6 {
		runStep(t, second)
	}
	final := snapshot(t, s, owner, v.RunID)
	if final.Answer != "B child A one|B child A two" {
		t.Fatalf("missing or unordered role delivery %+v", final)
	}
	phases := map[string]int{}
	for _, step := range final.Steps {
		if step.Workflow != nil {
			phases[step.Workflow.Phase]++
			if step.Workflow.Phase == "tool" && (step.NodeID != "find" || step.NodeRoleID != "reviewer" || step.Workflow.BindingID != "search") {
				t.Fatal("a shared tool lost its public ID or role association")
			}
		}
	}
	if phases["role_pre"] != 2 || phases["role_post"] != 2 || phases["tool"] != 4 {
		t.Fatal(phases)
	}
}

func TestHarnessWorkflowAPI(t *testing.T) {
	db := database(t)
	c := workflowFixture(t, db)
	c.Stream, c.IncludeSteps = false, new(true)
	latest := bindWorkflow("latest", "replace", "")
	latest.PublicID = new("prepare")
	latest.FollowLatest = true
	c.Workflows.Pre = []cfg.WorkflowBinding{latest}
	c.Workflows.Manual = []cfg.WorkflowBinding{bindWorkflow("onlymanual", "direct", "63")}
	c.Workflows.Post = []cfg.WorkflowBinding{bindWorkflow("published", "replace", "60")}
	publish(t, db, owner, save(t, db, owner, c))
	key := newAPIKey(t, db)
	if _, err := apikey.AuthorizeRun(db, key.UserID, "10", "50"); err == nil {
		t.Fatal("independent permission was granted")
	}
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) { return llm.Turn{Text: req.Query}, nil })
	for i, prefix := range []string{"A", "B"} {
		run, err := s.SubmitAPI(t.Context(), key, fmt.Sprint(i), "/onlymanual")
		if err != nil {
			t.Fatal(err)
		}
		workflowSQL(t, db, "UPDATE core_app_releases SET version_id=61 WHERE app_id=50")
		for range 3 {
			runStep(t, worker(s, "api"))
		}
		result, err := s.APIResult(t.Context(), key, run.RunID)
		if err != nil || result.Answer != "A "+prefix+" /onlymanual" {
			t.Fatalf("wrong API binding %+v %v", result, err)
		}
		if len(result.Steps) != 3 || result.Steps[0].NodeID != "prepare" || result.Steps[1].NodeID != "root" ||
			result.Steps[2].NodeID != "published" {
			t.Fatal("the non-streaming result lost its workflow node IDs")
		}
	}
}

func TestHarnessWorkflowWriteRecovery(t *testing.T) {
	for _, action := range []string{"expire", "pause", "cancel"} {
		t.Run(action, func(t *testing.T) {
			db := database(t)
			c := workflowFixture(t, db)
			// The write node has deliberately invalid content, so this fixture
			// cannot access a real memory service. Count the durable send boundary
			// and fail the subsequent receipt transaction to simulate worker loss.
			graph := strings.Replace(fmt.Sprintf(wfGraph, "ok", true), `"nodes":[`, `"nodes":[{"slug":"memory_write","id":"cccccccc","enable_short_term":true},`, 1)
			workflowSQL(t, db, "UPDATE core_app_versions SET snapshot=? WHERE id=60", graph)
			c.Workflows.Pre = []cfg.WorkflowBinding{bindWorkflow("writer", "reference", "60")}
			s := agentService(t, db, nil)
			v := debug(t, s, save(t, db, owner, c))
			workflowSQL(t, db, "CREATE TABLE sent(id TEXT)")
			workflowSQL(t, db, `CREATE TRIGGER count_sent AFTER UPDATE OF receipt ON harness_operations WHEN NEW.status='running' AND NEW.receipt<>'' BEGIN INSERT INTO sent(id) VALUES(NEW.step_id); END`)
			workflowSQL(t, db, `CREATE TRIGGER lose_receipt BEFORE UPDATE OF status ON harness_operations BEGIN SELECT RAISE(ABORT,'connection lost'); END`)
			if _, err := worker(s, "lost").Once(t.Context()); err == nil {
				t.Fatal("expected receipt rollback")
			}
			workflowSQL(t, db, "DROP TRIGGER lose_receipt")
			v = snapshot(t, s, owner, v.RunID)
			if v.Status != harness.Running {
				t.Fatalf("write not in flight %+v", v)
			}
			if action == "expire" {
				expire(t, db)
				runStep(t, worker(s, "replacement"))
				v = snapshot(t, s, owner, v.RunID)
			} else {
				var err error
				v, err = s.Control(t.Context(), owner, v.RunID, harness.Command{Action: action, CommandID: "stop", ExpectedRevision: v.Revision})
				if err != nil {
					t.Fatal(err)
				}
			}
			var sent int64
			if err := db.Table("sent").Count(&sent).Error; err != nil || sent != 1 || v.Status != harness.NeedsReconciliation || v.ErrorCode != "write_unconfirmed" || v.Steps[0].Status != harness.NeedsReconciliation || v.Answer != "" {
				t.Fatalf("sent=%d result=%+v err=%v", sent, v, err)
			}
			if ok, err := worker(s, "retry").Once(t.Context()); err != nil || ok {
				t.Fatal("ambiguous write was queued again", err)
			}
		})
	}
}

func TestHarnessWorkflowBoundaries(t *testing.T) {
	t.Run("optional", func(t *testing.T) {
		db := database(t)
		c := workflowFixture(t, db)
		workflowSQL(t, db, "UPDATE core_app_versions SET snapshot=? WHERE id=60", fmt.Sprintf(wfGraph, "", true))
		optional := bindWorkflow("missing", "replace", "60")
		optional.Optional = true
		c.Workflows.Pre = []cfg.WorkflowBinding{optional}
		c.Workflows.Post = []cfg.WorkflowBinding{bindWorkflow("guard", "review", "61")}
		s := agentService(t, db, func(r llm.Request) (llm.Turn, error) {
			if r.Query != "confidential" {
				t.Error("optional failure changed query")
			}
			return llm.Turn{Text: "answer"}, nil
		})
		c = save(t, db, owner, c)
		v := debug(t, s, c)
		if ok, err := worker(s, "missing").Once(t.Context()); !ok || err == nil {
			t.Fatal("invalid replacement accepted")
		}
		runStep(t, worker(s, "main"))
		runStep(t, worker(s, "review"))
		v = snapshot(t, s, owner, v.RunID)
		if !strings.Contains(v.Answer, "部分任务未完成") || v.Status != harness.Succeeded || v.ErrorCode != "" || v.Steps[0].Status != harness.Failed {
			t.Fatalf("optional failure %+v", v)
		}
		v, err := s.SubmitAgent(t.Context(), owner, model.OriginDebug, harness.Submission{DraftRevision: c.Revision, Query: "q", RequestID: "strict", FailurePolicy: "fail_fast"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := worker(s, "strict").Once(t.Context()); err == nil {
			t.Error("expected failed step")
		}
		if got := snapshot(t, s, owner, v.RunID); got.Status != harness.Failed || len(got.Steps) != 1 {
			t.Fatal("fail_fast continued")
		}
	})
	t.Run("denied", func(t *testing.T) {
		db := database(t)
		c := workflowFixture(t, db)
		c.Workflows.Pre = []cfg.WorkflowBinding{bindWorkflow("pre", "validate", "63")}
		s := agentService(t, db, nil)
		v := debug(t, s, save(t, db, owner, c))
		runStep(t, worker(s, "pre"))
		if got := snapshot(t, s, owner, v.RunID); got.ErrorCode != "workflow_rejected" || len(got.Steps) != 1 {
			t.Fatal("gate bypassed", got)
		}
	})
	t.Run("budget", func(t *testing.T) {
		db := database(t)
		c := workflowFixture(t, db)
		c.Workflows.Post = []cfg.WorkflowBinding{bindWorkflow("required", "review", "60")}
		c.Limits.MaxSteps = 1
		s := agentService(t, db, nil)
		c = save(t, db, owner, c)
		_, err := s.SubmitAgent(t.Context(), owner, model.OriginDebug, harness.Submission{DraftRevision: c.Revision, Query: "q", RequestID: "insufficient"})
		if err == nil {
			t.Error("no budget reserved for review")
		}
		count(t, db, &model.Run{}, 0)
	})
	t.Run("revoked", func(t *testing.T) {
		db := database(t)
		c := workflowFixture(t, db)
		pre := bindWorkflow("pre", "context", "60")
		pre.Optional = true
		c.Workflows.Pre = []cfg.WorkflowBinding{pre}
		s := agentService(t, db, nil)
		v := debug(t, s, save(t, db, owner, c))
		workflowSQL(t, db, "UPDATE core_app_releases SET enabled=false WHERE app_id=50")
		if _, err := worker(s, "revoked").Once(t.Context()); err == nil {
			t.Fatal("revoked workflow executed")
		}
		if got := snapshot(t, s, owner, v.RunID); got.ErrorCode != "access_denied" || len(got.Steps) != 1 {
			t.Fatal("revocation ignored", got)
		}
	})
	t.Run("mapping", func(t *testing.T) {
		db := database(t)
		c := workflowFixture(t, db)
		mapped := bindWorkflow("mapped", "replace", "62")
		mapped.Inputs = map[string]cfg.WorkflowInput{"flag": {Source: "step", StepID: "extract", Field: "passed"}}
		c.Workflows.Pre = []cfg.WorkflowBinding{bindWorkflow("extract", "reference", "63"), mapped}
		menu := bindWorkflow("selected", "direct", "61")
		menu.AllowSwitch = true
		c.Workflows.Manual = []cfg.WorkflowBinding{menu}
		s := agentService(t, db, func(r llm.Request) (llm.Turn, error) {
			if !strings.HasPrefix(r.Query, "false") || !strings.Contains(r.Query, "B false") || strings.Contains(r.Query, "执行失败") || strings.Contains(r.Query, "审核结果") {
				t.Error("hidden result, false or manual context", r.Query)
			}
			return llm.Turn{Text: "ok"}, nil
		})
		c = save(t, db, owner, c)
		v, err := s.SubmitAgent(t.Context(), owner, model.OriginDebug, harness.Submission{DraftRevision: c.Revision, Query: "q", RequestID: "map", Workflow: &cfg.WorkflowChoice{BindingID: "selected", Mode: "agent"}})
		if err != nil {
			t.Fatal(err)
		}
		for range 4 {
			runStep(t, worker(s, "mapped"))
		}
		if got := snapshot(t, s, owner, v.RunID); got.Answer != "ok" {
			t.Fatalf("%+v", got)
		}
	})
}

func TestHarnessWorkflowReferences(t *testing.T) {
	db := database(t)
	c := workflowFixture(t, db)
	target := model.Scope{WorkspaceID: "10", AppID: "31", UserID: "21"}
	child := initTeam(t, db, target)
	child.RootRole.Prompt = "referenced"
	child.Workflows.Pre = []cfg.WorkflowBinding{bindWorkflow("pre", "replace", "60")}
	child.RootRole.Workflows.Pre = []cfg.WorkflowBinding{bindWorkflow("rolepre", "replace", "61")}
	child.RootRole.Workflows.Post = []cfg.WorkflowBinding{bindWorkflow("rolepost", "replace", "60")}
	child.Workflows.Post = []cfg.WorkflowBinding{bindWorkflow("post", "replace", "61")}
	child.Workflows.Tools = []cfg.WorkflowBinding{bindWorkflow("grant", "tool", "61")}
	child.Workflows.Tools[0].RoleIDs = []string{"root"}
	publish(t, db, target, save(t, db, target, child))
	c.RootRole.AllowTemporary = true
	c.Roles = []cfg.Role{{ID: "review", Name: "复核", Required: true, AppID: target.AppID}}
	c.Delegations = []cfg.Delegation{{From: "root", To: "review"}}
	c.Workflows.Pre = []cfg.WorkflowBinding{bindWorkflow("pre", "reference", "60")}
	c = save(t, db, owner, c)
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		switch req.System {
		case "referenced":
			if len(req.Tools) != 1 || !strings.HasPrefix(req.Tools[0].Name, "wf_") || req.Query != "B A assigned" {
				t.Error("referenced team permissions or input changed")
			}
			return llm.Turn{Text: "child"}, nil
		case "temp":
			if len(req.Tools) != 0 || req.Query != "only" {
				t.Error("temporary assistant inherited permissions")
			}
			return llm.Turn{Text: "temporary"}, nil
		}
		if len(req.History) == 0 {
			return llm.Turn{Calls: []llm.Call{delegate("a", "review", "assigned"), call("b", "create_assistant", `{"name":"draft","prompt":"temp","task":"only"}`)}}, nil
		}
		return llm.Turn{Text: strings.Join(req.History[0].Results, "/")}, nil
	})
	v := debug(t, s, c)
	for range 9 {
		runStep(t, worker(s, "reference"))
	}
	got := snapshot(t, s, owner, v.RunID)
	if got.Answer != "B A child/temporary" {
		t.Fatalf("reference lost its workflow rules: %+v", got)
	}
	var workflowIDs []string
	for _, step := range got.Steps {
		if step.Workflow != nil {
			workflowIDs = append(workflowIDs, step.NodeID)
		}
	}
	if !slices.Equal(workflowIDs, []string{"pre", "review.pre", "review.rolepre", "review.rolepost", "review.post"}) {
		t.Fatalf("duplicate binding IDs across referenced teams: %v", workflowIDs)
	}
}

func TestHarnessWorkflowToolValidation(t *testing.T) {
	db := database(t)
	c := team(workflowFixture(t, db))
	b := bindWorkflow("allowed", "tool", "62")
	b.Inputs = map[string]cfg.WorkflowInput{"flag": {Source: "constant", Value: false}}
	c.RootRole.Workflows.Tools = []cfg.WorkflowBinding{b}
	c = save(t, db, owner, c)
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		for _, tool := range req.Tools {
			if strings.HasPrefix(tool.Name, "wf_") {
				if strings.Contains(string(tool.Schema), "flag") {
					t.Error("constant advertised to model")
				}
				return llm.Turn{Calls: []llm.Call{delegate("a", "reviewer", "private"), call("b", tool.Name, `{"flag":true}`)}}, nil
			}
		}
		return llm.Turn{}, errors.New("workflow missing")
	})
	v := debug(t, s, c)
	if ok, err := worker(s, "untrusted").Once(t.Context()); !ok || err == nil {
		t.Fatal("tampered call was not rejected")
	}
	if got := snapshot(t, s, owner, v.RunID); got.ErrorCode != "invalid_action" || len(got.Steps) != 1 {
		t.Fatalf("partial dispatch %+v", got)
	}
}

func TestHarnessWorkflowChildArguments(t *testing.T) {
	for _, tc := range []struct {
		name, args string
		valid      bool
	}{
		{"typed", `{"test":"合同编号","limit":0,"flag":false,"tags":["中文"],"options":{"key":"value"},"score":0.5}`, true},
		{"omit_optional", `{"test":"合同编号","limit":0,"flag":false}`, true},
		{"missing", `{"limit":0}`, false},
		{"null", `{"test":null,"limit":0}`, false},
		{"private_default", `{"test":"合同编号"}`, false},
		{"wrong_type", `{"test":"合同编号","limit":"0"}`, false},
		{"override_text", `{"test":"合同编号","limit":0,"text":"替换"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := database(t)
			c := team(workflowFixture(t, db))
			graph := fmt.Sprintf(wfGraph, "{{aabbccdd.text}}/{{aabbccdd.test}}/{{aabbccdd.limit}}/{{aabbccdd.flag}}", true)
			graph = strings.Replace(graph, `{"name":"flag","type":"bool","required":false}`, `
				{"name":"test","type":"string"},
				{"name":"limit","type":"int","value":9876},
				{"name":"flag","type":"bool"},
				{"name":"tags","type":"array"},
				{"name":"options","type":"object"},
				{"name":"score","type":"float"}`, 1)
			workflowSQL(t, db, "UPDATE core_app_versions SET snapshot=? WHERE id=62", graph)
			b := bindWorkflow("lookup", "tool", "62")
			b.Inputs = map[string]cfg.WorkflowInput{
				"text":    {Source: "current"},
				"test":    {Source: "argument", Required: true, Description: "待提取的字段名"},
				"limit":   {Source: "argument", Required: true},
				"flag":    {Source: "argument"},
				"tags":    {Source: "argument"},
				"options": {Source: "argument"},
				"score":   {Source: "argument"},
			}
			c.Roles[0].Workflows.Tools = []cfg.WorkflowBinding{b}
			c = save(t, db, owner, c)
			s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
				if len(req.History) > 0 {
					return llm.Turn{Text: req.History[0].Results[0]}, nil
				}
				if req.System != "sub" {
					if len(req.Tools) != 1 || req.Tools[0].Name != "delegate" {
						t.Error("child tool leaked to root")
					}
					return llm.Turn{Calls: []llm.Call{delegate("d", "reviewer", "任务正文")}}, nil
				}
				if len(req.Tools) != 1 || !strings.HasPrefix(req.Tools[0].Name, "wf_") {
					return llm.Turn{}, errors.New("child workflow tool missing")
				}
				tool := req.Tools[0]
				var schema struct {
					Properties map[string]struct {
						Type, Description string
						Items             json.RawMessage
					}
					Required             []string
					AdditionalProperties *bool
				}
				if err := json.Unmarshal(tool.Schema, &schema); err != nil {
					return llm.Turn{}, err
				}
				p := schema.Properties
				if len(p) != 6 || p["test"].Type != "string" || p["test"].Description != "待提取的字段名" ||
					p["options"].Type != "object" || p["score"].Type != "number" ||
					p["limit"].Type != "integer" || p["flag"].Type != "boolean" || p["tags"].Type != "array" ||
					string(p["tags"].Items) != "{}" || !slices.Equal(schema.Required, []string{"test", "limit"}) ||
					schema.AdditionalProperties == nil || *schema.AdditionalProperties || strings.Contains(string(tool.Schema), "9876") {
					t.Errorf("unexpected tool schema %s", tool.Schema)
				}
				return llm.Turn{Calls: []llm.Call{call("w", tool.Name, tc.args)}}, nil
			})
			v := debug(t, s, c)
			w := worker(s, "arguments")
			runStep(t, w)
			if !tc.valid {
				if ok, err := w.Once(t.Context()); !ok || err == nil {
					t.Fatal("invalid child call accepted")
				}
				if got := snapshot(t, s, owner, v.RunID); got.ErrorCode != "invalid_action" || len(got.Steps) != 2 {
					t.Fatalf("invalid call dispatched %+v", got)
				}
				return
			}
			for range 4 {
				runStep(t, w)
			}
			if got := snapshot(t, s, owner, v.RunID); !strings.Contains(got.Answer, "任务正文/合同编号/0/false") {
				t.Fatalf("incorrect workflow arguments %+v", got)
			}
		})
	}
}

func TestHarnessWorkflowResume(t *testing.T) {
	db := database(t)
	c := workflowFixture(t, db)
	before := bindWorkflow("before", "replace", "")
	before.FollowLatest = true
	selected := bindWorkflow("selected", "direct", "")
	selected.FollowLatest = true
	selected.ReuseFrom = before.ID
	c.Workflows.Pre = []cfg.WorkflowBinding{before}
	c.Workflows.Manual = []cfg.WorkflowBinding{selected}
	c = save(t, db, owner, c)
	s := agentService(t, db, nil)
	v, err := s.SubmitAgent(t.Context(), owner, model.OriginDebug, harness.Submission{RequestID: "paused", DraftRevision: c.Revision, Query: "raw", Workflow: &cfg.WorkflowChoice{BindingID: "selected"}})
	if err != nil {
		t.Fatal(err)
	}
	runStep(t, worker(s, "first"))
	v = snapshot(t, s, owner, v.RunID)
	control := func(action string) {
		t.Helper()
		v, err = s.Control(t.Context(), owner, v.RunID, harness.Command{CommandID: action, ExpectedRevision: v.Revision, Action: action})
		if err != nil {
			t.Fatal(err)
		}
	}
	control("pause")
	workflowSQL(t, db, "UPDATE core_app_releases SET version_id=61 WHERE app_id=50")
	s = agentService(t, db, nil)
	control("resume")
	runStep(t, worker(s, "second"))
	v = snapshot(t, s, owner, v.RunID)
	if v.Answer != "A A raw" || len(v.Steps) != 2 || v.Steps[1].Workflow.Reused {
		t.Fatalf("reused different inputs or switched version: %+v", v)
	}
	count(t, db, &model.Operation{}, 2)
}
