package harness_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
)

func TestHarnessWorkflowHandoff(t *testing.T) {
	for _, blocked := range []int{0, 1, 2} {
		t.Run(fmt.Sprintf("reject_%d", blocked), func(t *testing.T) {
			db := database(t)
			c := team(workflowFixture(t, db))
			c.FailurePolicy = "best_effort"
			c.Roles[0].Required = false
			c.Delegations[0].Workflows = []cfg.WorkflowBinding{
				bindWorkflow("one", "validate", "60"), bindWorkflow("two", "validate", "61"),
			}
			if blocked > 0 {
				c.Delegations[0].Workflows[blocked-1].VersionID = "63"
			}
			c.Roles[0].Workflows.Pre = []cfg.WorkflowBinding{bindWorkflow("before", "replace", "60")}
			c.Roles[0].Workflows.Post = []cfg.WorkflowBinding{bindWorkflow("after", "replace", "61")}
			c.RootRole.Workflows.Post = []cfg.WorkflowBinding{bindWorkflow("parent", "replace", "60")}
			c = save(t, db, owner, c)
			calls := 0
			s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
				calls++
				if req.System == "sub" {
					if req.Query != "A confidential-output" || blocked > 0 {
						t.Error("child received incorrect or rejected output")
					}
					return llm.Turn{Text: "final"}, nil
				}
				if len(req.Tools) != 0 || calls != 1 {
					t.Error("fixed workflow is offered as an optional delegation")
				}
				return llm.Turn{Text: "confidential-output"}, nil
			})
			v := debug(t, s, c)
			w := worker(s, "handoff")
			phases := []string{"", "handoff", "handoff", "role_pre", "", "role_post", "role_post"}
			if blocked > 0 {
				phases = phases[:1+blocked]
			}
			for i, phase := range phases {
				current := snapshot(t, s, owner, v.RunID)
				raw, _ := json.Marshal(current)
				if !current.PreviewsHidden || strings.Contains(string(raw), "confidential-output") || len(current.Steps) != i+1 {
					t.Fatalf("premature dispatch or leaked upstream text %+v", current)
				}
				step := current.Steps[i]
				if phase != "" && (step.Workflow == nil || step.Workflow.Phase != phase) || phase == "" && step.Kind != "agent.turn" {
					t.Fatalf("unexpected step %d %+v", i, step)
				}
				if phase == "handoff" && (step.ParentID != "root" || step.NodeRoleID != "reviewer" ||
					step.NodeID != c.Delegations[0].Workflows[i-1].ID) {
					t.Fatal("edge lost its invocation")
				}
				runStep(t, w)
			}
			got := snapshot(t, s, owner, v.RunID)
			if blocked > 0 {
				if calls != 1 || got.ErrorCode != "workflow_rejected" || got.Answer != "" || len(got.Steps) != blocked+1 || !got.Steps[blocked].Workflow.Rejected {
					t.Fatalf("gate bypass %+v", got)
				}
			} else if calls != 2 || got.Status != harness.Succeeded || got.Answer != "A B final" {
				t.Fatalf("incorrect final answer %+v", got)
			}
		})
	}
}

func TestHarnessWorkflowHandoffArguments(t *testing.T) {
	arguments := func(args string) llm.Turn {
		return llm.Turn{Calls: []llm.Call{call("one", "handoff", args)}}
	}
	for _, tc := range []struct {
		name     string
		turn     llm.Turn
		optional bool
		failure  string
	}{
		{"typed", arguments(`{"task":"订单","inputs":{"test":"SO-123","flag":false}}`), false, ""},
		{"optional_text", llm.Turn{Text: "普通正文"}, true, ""},
		{"missing", arguments(`{"task":"订单","inputs":{}}`), false, "workflow_input"},
		{"body_not_inputs", llm.Turn{Text: `{"task":"订单","inputs":{"test":"SO-123"}}`}, false, "workflow_input"},
		{"wrong_type", arguments(`{"task":"订单","inputs":{"test":1}}`), false, "workflow_input"},
		{"unknown", arguments(`{"task":"订单","inputs":{"test":"SO-123","hidden":"override"}}`), false, "workflow_input"},
		{"forged_target", arguments(`{"task":"订单","role_id":"reviewer","inputs":{"test":"SO-123"}}`), false, "invalid_action"},
		{"bypass", llm.Turn{Calls: []llm.Call{delegate("d", "reviewer", "skip")}}, false, "invalid_action"},
		{"mixed", llm.Turn{Calls: []llm.Call{call("a", "handoff", `{"task":"a","inputs":{"test":"123"}}`), call("b", "handoff", `{"task":"b","inputs":{"test":"123"}}`)}}, false, "invalid_action"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := database(t)
			c := team(workflowFixture(t, db))
			graph := fmt.Sprintf(wfGraph, "{{aabbccdd.text}}/{{aabbccdd.test}}/{{aabbccdd.flag}}", true)
			graph = strings.Replace(graph, `{"name":"flag"`, `{"name":"test","type":"string","value":"private-default"},{"name":"flag"`, 1)
			workflowSQL(t, db, "UPDATE core_app_versions SET snapshot=? WHERE id IN (60,61)", graph)
			first := bindWorkflow("first", "validate", "60")
			first.Inputs = map[string]cfg.WorkflowInput{"test": {Source: "argument", Description: "提取订单号"}, "flag": {Source: "argument"}}
			second := bindWorkflow("second", "replace", "61")
			second.Inputs = map[string]cfg.WorkflowInput{"test": {Source: "argument", Required: !tc.optional}, "flag": {Source: "step", StepID: "first", Field: "passed"}}
			c.Delegations[0].Workflows = []cfg.WorkflowBinding{first, second}
			c = save(t, db, owner, c)
			s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
				if req.System == "sub" {
					want := "订单/SO-123/true"
					if tc.optional {
						want = "普通正文/private-default/true"
					}
					if req.Query != want || len(req.Tools) != 0 || tc.failure != "" {
						t.Errorf("unexpected child query %q", req.Query)
					}
					return llm.Turn{Text: "complete"}, nil
				}
				if len(req.Tools) != 1 || req.Tools[0].Name != "handoff" || !strings.Contains(req.System, "handoff") {
					return llm.Turn{}, errors.New("missing handoff contract")
				}
				raw := string(req.Tools[0].Schema)
				if !strings.Contains(raw, `"description":"提取订单号"`) || !strings.Contains(raw, `"task"`) || !strings.Contains(raw, `"inputs"`) || strings.Contains(raw, "private-default") || strings.Contains(raw, `"required":["test"]`) == tc.optional {
					t.Errorf("unexpected structured output contract %s", raw)
				}
				return tc.turn, nil
			})
			v := debug(t, s, c)
			w := worker(s, "typed")
			if tc.failure != "" {
				if ok, err := w.Once(t.Context()); !ok || err == nil {
					t.Error("invalid upstream output accepted")
				}
				if got := snapshot(t, s, owner, v.RunID); got.ErrorCode != tc.failure || len(got.Steps) != 1 || got.Answer != "" {
					t.Fatalf("invalid handoff dispatch %+v", got)
				}
				return
			}
			for range 4 {
				runStep(t, w)
			}
			if got := snapshot(t, s, owner, v.RunID); got.Answer != "complete" || got.Status != harness.Succeeded {
				t.Fatalf("missing child answer %+v", got)
			}
		})
	}
}

func TestHarnessWorkflowHandoffBranches(t *testing.T) {
	for _, failure := range []string{"none", "first", "both"} {
		t.Run(failure, func(t *testing.T) {
			db := database(t)
			c := team(workflowFixture(t, db))
			c.FailurePolicy = "best_effort"
			c.Roles = append(c.Roles, cfg.Role{ID: "second", Name: "复查员", Prompt: "second"}, cfg.Role{ID: "helper", Name: "查询员", Prompt: "helper"})
			c.Delegations[0].Workflows = []cfg.WorkflowBinding{bindWorkflow("review", "replace", "60"), bindWorkflow("check", "validate", "60")}
			other := bindWorkflow("second", "replace", "62")
			other.PublicID = new("second_input")
			other.Inputs = map[string]cfg.WorkflowInput{"flag": {Source: "argument", Required: true}}
			c.Delegations = append(c.Delegations, cfg.Delegation{From: "root", To: "second", Workflows: []cfg.WorkflowBinding{other}}, cfg.Delegation{From: "root", To: "helper"})
			c.Limits.MaxChildren = 3
			c.Limits.MaxSteps = 8
			c = save(t, db, owner, c)
			s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
				switch req.System {
				case "helper":
					return llm.Turn{Text: "helper-result"}, nil
				case "sub":
					if req.Query != "A source" || len(req.History) != 0 {
						t.Error("branch one mixed data")
					}
					if failure != "none" {
						return llm.Turn{}, errors.New("optional failure")
					}
					return llm.Turn{Text: "first"}, nil
				case "second":
					if req.Query != "false" || len(req.History) != 0 {
						t.Error("branch two mixed data")
					}
					if failure == "both" {
						return llm.Turn{}, errors.New("optional failure")
					}
					return llm.Turn{Text: "second"}, nil
				default:
					if len(req.Tools) != 2 || req.Tools[0].Name != "delegate" || strings.Contains(string(req.Tools[0].Schema), "reviewer") || strings.Contains(string(req.Tools[0].Schema), "second") || req.Tools[1].Name != "handoff" {
						t.Error("regular delegation mixed with fixed workflows")
					}
					if len(req.History) == 0 {
						return llm.Turn{Calls: []llm.Call{delegate("d", "helper", "ordinary")}}, nil
					}
					if len(req.History) != 1 || req.History[0].Results[0] != "helper-result" {
						return llm.Turn{}, errors.New("unexpected parent continuation")
					}
					return llm.Turn{Calls: []llm.Call{call("out", "handoff", `{"task":"source","inputs":{"flag":false}}`)}}, nil
				}
			})
			v := debug(t, s, c)
			w := worker(s, "parallel")
			for i := range 8 {
				if ok, err := w.Once(t.Context()); !ok || err != nil && (failure == "none" || i < 6) {
					t.Fatalf("step %d failed %v", i, err)
				}
			}
			got := snapshot(t, s, owner, v.RunID)
			switch failure {
			case "none":
				if got.Answer != "first\n\nsecond" || got.Status != harness.Succeeded {
					t.Fatalf("misordered join %+v", got)
				}
			case "first":
				if got.Status != harness.Succeeded || !strings.HasPrefix(got.Answer, "second") || !strings.Contains(got.Answer, "评审员") {
					t.Fatalf("missing partial answer %+v", got)
				}
			case "both":
				if got.Status != harness.Failed || got.Answer != "" {
					t.Fatalf("all failed branches accepted %+v", got)
				}
			}
		})
	}
}

func TestHarnessWorkflowHandoffRecovery(t *testing.T) {
	t.Run("budget", func(t *testing.T) {
		db := database(t)
		c := team(workflowFixture(t, db))
		c.Delegations[0].Workflows = []cfg.WorkflowBinding{bindWorkflow("first", "validate", "60"), bindWorkflow("second", "validate", "61")}
		c.Limits.MaxSteps = 3
		c = save(t, db, owner, c)
		s := agentService(t, db, nil)
		_, err := s.SubmitAgent(t.Context(), owner, model.OriginDebug, harness.Submission{RequestID: "budget", DraftRevision: c.Revision, Query: "too few steps"})
		if !errors.Is(err, cfg.ErrInvalid) {
			t.Fatalf("missing fixed steps not reserved: %v", err)
		}
		count(t, db, &model.Step{}, 0)
	})
	t.Run("pin_nested_team", func(t *testing.T) {
		db := database(t)
		c := workflowFixture(t, db)
		target := model.Scope{WorkspaceID: "10", AppID: "31", UserID: "21"}
		child := team(initTeam(t, db, target))
		child.RootRole.Prompt = "referenced"
		child.Delegations[0].Workflows = []cfg.WorkflowBinding{bindWorkflow("inner", "replace", "61")}
		child.Delegations[0].Workflows[0].PublicID = new("clean")
		publish(t, db, target, save(t, db, target, child))
		c.Roles = []cfg.Role{{ID: "team", PublicID: new("audit"), Name: "复核", AppID: target.AppID, Required: true}}
		latest := bindWorkflow("latest", "replace", "")
		latest.FollowLatest = true
		c.Delegations = []cfg.Delegation{{From: "root", To: "team", Workflows: []cfg.WorkflowBinding{bindWorkflow("outer", "validate", "60"), latest}}}
		c.Limits.MaxSteps = 6
		c = save(t, db, owner, c)
		gen := func(req llm.Request) (llm.Turn, error) {
			switch req.System {
			case "private prompt":
				return llm.Turn{Text: "initial"}, nil
			case "referenced":
				if req.Query != "A initial" || len(req.Tools) != 0 {
					return llm.Turn{}, errors.New("lost alias input or direct delegation exposed")
				}
				return llm.Turn{Text: "next"}, nil
			case "sub":
				if req.Query != "B next" {
					t.Error("inner fixed workflow skipped")
				}
				return llm.Turn{Text: "nested answer"}, nil
			}
			return llm.Turn{}, errors.New("unexpected model")
		}
		s := agentService(t, db, gen)
		v := debug(t, s, c)
		for range 2 {
			runStep(t, worker(s, "before"))
		}
		v = snapshot(t, s, owner, v.RunID)
		control := func(action string) {
			t.Helper()
			var err error
			v, err = s.Control(t.Context(), owner, v.RunID, harness.Command{CommandID: action, ExpectedRevision: v.Revision, Action: action})
			if err != nil {
				t.Fatal(err)
			}
		}
		control("pause")
		workflowSQL(t, db, "UPDATE core_app_releases SET version_id=61 WHERE app_id=50")
		s = agentService(t, db, gen)
		control("resume")
		for range 4 {
			runStep(t, worker(s, "after"))
		}
		got := snapshot(t, s, owner, v.RunID)
		if got.Answer != "nested answer" || len(got.Steps) != 6 || got.Steps[2].Workflow.VersionID != "60" ||
			got.Steps[4].NodeID != "audit.clean" || got.Steps[4].NodeRoleID != "team.reviewer" ||
			got.Steps[4].Workflow.BindingID != "inner" || got.Steps[5].NodeID != "audit.reviewer" {
			t.Fatalf("incorrect recovery %+v", got)
		}
		count(t, db, &model.Operation{}, 6)
	})
}

func TestHarnessDelegationTriggers(t *testing.T) {
	for _, tc := range []struct {
		name, trigger string
		bypass        bool
	}{
		{"legacy", "", false}, {"choose", "on_demand", false}, {"automatic", "sequence", false}, {"no_shortcut", "sequence", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := database(t)
			c := team(setupTeam(t, db))
			automatic := tc.trigger == "sequence"
			c.Delegations[0].Trigger = tc.trigger
			if tc.trigger == "on_demand" {
				c.Delegations[0].Description = "只在需要复核时调用"
			}
			c = save(t, db, owner, c)
			generate := func(req llm.Request) (llm.Turn, error) {
				if req.System == "sub" {
					if req.Query != "正文" || len(req.Tools) != 0 {
						t.Error("invalid task or inherited tools")
					}
					return llm.Turn{Text: "评审意见"}, nil
				}
				if automatic {
					if len(req.Tools) != 0 || len(req.History) != 0 {
						t.Error("automatic edge offered as tool or caused second turn")
					}
					if !tc.bypass {
						return llm.Turn{Text: "正文"}, nil
					}
				} else {
					if len(req.Tools) != 1 || req.Tools[0].Name != "delegate" || !strings.Contains(req.Tools[0].Description, c.Delegations[0].Description) {
						return llm.Turn{}, errors.New("missing discretionary delegation")
					}
					if len(req.History) > 0 {
						if len(req.History[0].Results) != 1 || req.History[0].Results[0] != "评审意见" {
							t.Error("missing result")
						}
						return llm.Turn{Text: "汇总"}, nil
					}
				}
				return llm.Turn{Calls: []llm.Call{delegate("pick", "reviewer", "正文")}}, nil
			}
			s := agentService(t, db, generate)
			v := debug(t, s, c)
			w := worker(s, "trigger")
			if tc.bypass {
				if ok, err := w.Once(t.Context()); !ok || err == nil {
					t.Fatal("invalid delegation accepted")
				}
				got := snapshot(t, s, owner, v.RunID)
				if got.ErrorCode != "invalid_action" || len(got.Steps) != 1 {
					t.Fatalf("bypass %+v", got)
				}
				return
			}
			want, count := "汇总", 3
			if automatic {
				want, count = "评审意见", 2
			}
			for range count {
				runStep(t, w)
			}
			got := snapshot(t, s, owner, v.RunID)
			if got.Answer != want || got.Status != harness.Succeeded || len(got.Steps) != count {
				t.Fatalf("incorrect delegation %+v", got)
			}
		})
	}
}

func TestHarnessOnDemandBranch(t *testing.T) {
	for _, tc := range []struct{ name, args, failure string }{
		{"skip", "", ""},
		{"invoke", `{"task":"确认","inputs":{"flag":false}}`, ""},
		{"rejected", `{"task":"确认","inputs":{"flag":false}}`, "workflow_rejected"},
		{"missing", `{"task":"确认","inputs":{}}`, "workflow_input"},
		{"wrong_type", `{"task":"确认","inputs":{"flag":"false"}}`, "workflow_input"},
		{"unknown", `{"task":"确认","inputs":{"flag":false,"hidden":"x"}}`, "workflow_input"},
		{"wrong_target", `{"task":"确认","inputs":{"flag":true},"role_id":"other"}`, "invalid_action"},
		{"direct", `{"role_id":"reviewer","task":"bypass"}`, "invalid_action"},
		{"forged", `{"task":"确认","inputs":{"flag":true}}`, "invalid_action"},
		{"budget", `{"task":"确认","inputs":{"flag":false}}`, "budget_exceeded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := database(t)
			c := team(workflowFixture(t, db))
			gate := bindWorkflow("check", "validate", "60")
			if tc.name == "rejected" {
				gate.VersionID = "63"
			}
			transform := bindWorkflow("values", "replace", "62")
			transform.Inputs = map[string]cfg.WorkflowInput{"flag": {Source: "argument", Required: true, Description: "是否复核"}}
			c.Delegations[0].Workflows = []cfg.WorkflowBinding{gate, transform}
			c.Delegations[0].Trigger = "on_demand"
			c.Delegations[0].Description = "仅复核资料时使用"
			c.Limits.MaxSteps = 5
			if tc.name == "skip" {
				c.Limits.MaxSteps = 1
			}
			if tc.name == "budget" {
				c.Limits.MaxSteps = 4
			}
			c = save(t, db, owner, c)
			generate := func(req llm.Request) (llm.Turn, error) {
				if req.System == "sub" {
					if req.Query != "false" || tc.name != "invoke" || len(req.Tools) != 0 {
						t.Errorf("invalid or rejected task %+v", req)
					}
					return llm.Turn{Text: "复核意见"}, nil
				}
				if len(req.Tools) != 1 || !strings.HasPrefix(req.Tools[0].Name, "branch_") || !strings.Contains(req.Tools[0].Description, "仅复核资料时使用") || !strings.Contains(req.Tools[0].Description, "评审员") || strings.Contains(req.System, "handoff") {
					return llm.Turn{}, errors.New("branch missing or incorrectly mandatory")
				}
				tool := req.Tools[0]
				for _, fragment := range []string{`"task"`, `"inputs"`, `"type":"boolean"`, `"required":["flag"]`, "是否复核"} {
					if !strings.Contains(string(tool.Schema), fragment) {
						t.Errorf("missing %s in %s", fragment, tool.Schema)
					}
				}
				if tc.name == "skip" {
					return llm.Turn{Text: "跳过"}, nil
				}
				if len(req.History) > 0 {
					if len(req.History[0].Results) != 1 || req.History[0].Results[0] != "复核意见" {
						t.Error("missing branch answer")
					}
					return llm.Turn{Text: "最终答复"}, nil
				}
				name := tool.Name
				if tc.name == "direct" {
					name = "delegate"
				}
				if tc.name == "forged" {
					name = "branch_forged"
				}
				return llm.Turn{Calls: []llm.Call{call("pick", name, tc.args)}}, nil
			}
			s := agentService(t, db, generate)
			v := debug(t, s, c)
			w := worker(s, "ondemand")
			if tc.failure != "" && tc.failure != "workflow_rejected" && tc.failure != "budget_exceeded" {
				if ok, err := w.Once(t.Context()); !ok || err == nil {
					t.Error("invalid branch arguments accepted")
				}
			} else {
				runStep(t, w)
			}
			switch tc.name {
			case "invoke":
				runStep(t, w)
				s = agentService(t, db, generate)
				for range 3 {
					runStep(t, worker(s, "restart"))
				}
				got := snapshot(t, s, owner, v.RunID)
				if got.Status != harness.Succeeded || got.Answer != "最终答复" || len(got.Steps) != 5 || got.Steps[1].Workflow.BindingID != "check" || got.Steps[2].Workflow.BindingID != "values" || got.Steps[3].NodeID != "reviewer" || got.Steps[4].NodeID != "root" {
					t.Fatalf("incorrect branch %+v", got)
				}
			case "skip":
				if got := snapshot(t, s, owner, v.RunID); got.Status != harness.Succeeded || got.Answer != "跳过" || len(got.Steps) != 1 {
					t.Fatalf("skipped branch executed %+v", got)
				}
			case "rejected":
				runStep(t, w)
				if got := snapshot(t, s, owner, v.RunID); got.ErrorCode != tc.failure || len(got.Steps) != 2 || !got.Steps[1].Workflow.Rejected {
					t.Fatalf("gate bypassed %+v", got)
				}
			default:
				if got := snapshot(t, s, owner, v.RunID); got.ErrorCode != tc.failure || len(got.Steps) != 1 || got.Answer != "" {
					t.Fatalf("unexpected branch execution %+v", got)
				}
			}
		})
	}
}

func TestHarnessBranchIsolation(t *testing.T) {
	t.Run("external_request_pins_trigger", func(t *testing.T) {
		db := database(t)
		c := team(workflowFixture(t, db))
		c.Delegations[0].Trigger = "on_demand"
		c.Delegations[0].Workflows = []cfg.WorkflowBinding{bindWorkflow("lookup", "replace", "60")}
		c = save(t, db, owner, c)
		publish(t, db, owner, c)
		scope := newAPIKey(t, db)
		s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
			if req.System == "sub" {
				return llm.Turn{Text: req.Query}, nil
			}
			if len(req.Tools) != 1 || !strings.HasPrefix(req.Tools[0].Name, "branch_") {
				return llm.Turn{}, errors.New("lost pinned trigger")
			}
			if len(req.History) == 0 {
				return llm.Turn{Calls: []llm.Call{call("pick", req.Tools[0].Name, `{"task":"lookup"}`)}}, nil
			}
			return llm.Turn{Text: "final " + req.History[0].Results[0]}, nil
		})
		r, err := s.SubmitAPI(t.Context(), scope, "before", "question")
		if err != nil {
			t.Fatal(err)
		}
		c.Delegations[0].Trigger = "sequence"
		publish(t, db, owner, save(t, db, owner, c))
		for i := range 4 {
			runStep(t, worker(s, "api"))
			got, err := s.APIResult(t.Context(), scope, r.RunID)
			if err != nil || (i < 3 && got.Answer != "") || (i == 3 && (got.Answer != "final A lookup" || got.Status != harness.Succeeded)) {
				t.Fatalf("step %d exposed intermediate data or used another release: %+v %v", i, got, err)
			}
		}
	})
	t.Run("independent_arguments_and_order", func(t *testing.T) {
		db := database(t)
		c := team(workflowFixture(t, db))
		choose := bindWorkflow("conditional", "replace", "62")
		choose.Inputs = map[string]cfg.WorkflowInput{"flag": {Source: "argument", Required: true}}
		c.Delegations[0].Trigger = "on_demand"
		c.Delegations[0].Workflows = []cfg.WorkflowBinding{choose}
		// The same parameter name has a different type in the automatic path.
		body := strings.Replace(fmt.Sprintf(wfGraph, "{{aabbccdd.text}}/{{aabbccdd.flag}}", true), `"type":"bool"`, `"type":"string"`, 1)
		workflowSQL(t, db, "UPDATE core_app_versions SET snapshot=? WHERE id=61", body)
		final := bindWorkflow("mandatory", "replace", "61")
		final.Inputs = map[string]cfg.WorkflowInput{"flag": {Source: "argument", Required: true}}
		c.Roles = append(c.Roles, cfg.Role{ID: "final", Name: "终审", Prompt: "final", Required: true})
		c.Delegations = append(c.Delegations, cfg.Delegation{From: "root", To: "final", Trigger: "sequence", Workflows: []cfg.WorkflowBinding{final}})
		c.Limits.MaxChildren = 3
		c.Limits.MaxSteps = 8
		c = save(t, db, owner, c)
		s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
			switch req.System {
			case "sub":
				return llm.Turn{Text: req.Query}, nil
			case "final":
				if req.Query != "combined/ready" {
					t.Errorf("unexpected final task %s", req.Query)
				}
				return llm.Turn{Text: "accepted"}, nil
			}
			if len(req.Tools) != 2 || req.Tools[1].Name != "handoff" || !strings.Contains(string(req.Tools[0].Schema), "boolean") || strings.Contains(string(req.Tools[1].Schema), "boolean") {
				return llm.Turn{}, errors.New("branch schemas conflated")
			}
			if len(req.History) == 0 {
				return llm.Turn{Calls: []llm.Call{call("x", req.Tools[0].Name, `{"task":"x","inputs":{"flag":false}}`), call("y", req.Tools[0].Name, `{"task":"y","inputs":{"flag":true}}`)}}, nil
			}
			if strings.Join(req.History[0].Results, ",") != "false,true" {
				return llm.Turn{}, errors.New("wrong order or shared input map")
			}
			return llm.Turn{Calls: []llm.Call{call("final", "handoff", `{"task":"combined","inputs":{"flag":"ready"}}`)}}, nil
		})
		v := debug(t, s, c)
		for range 8 {
			runStep(t, worker(s, "mixed"))
		}
		got := snapshot(t, s, owner, v.RunID)
		if got.Status != harness.Succeeded || got.Answer != "accepted" || got.Steps[1].TaskID == got.Steps[2].TaskID {
			t.Fatalf("unexpected mixed-mode result %+v", got)
		}
	})
	t.Run("nested_pinned_branch", func(t *testing.T) {
		db := database(t)
		c := workflowFixture(t, db)
		alias := model.Scope{WorkspaceID: "10", AppID: "31", UserID: "21"}
		child := team(initTeam(t, db, alias))
		child.RootRole.Prompt = "alias"
		b := bindWorkflow("pinned", "replace", "")
		b.FollowLatest = true
		child.Delegations[0].Trigger = "on_demand"
		child.Delegations[0].Workflows = []cfg.WorkflowBinding{b}
		publish(t, db, alias, save(t, db, alias, child))
		c.Roles = []cfg.Role{{ID: "child", Name: "审核团队", AppID: alias.AppID, Required: true}}
		c.Delegations = []cfg.Delegation{{From: "root", To: "child", Trigger: "sequence"}}
		c = save(t, db, owner, c)
		s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
			switch req.System {
			case "private prompt":
				if len(req.Tools) != 0 {
					t.Error("alias grants escaped their scope")
				}
				return llm.Turn{Text: "review"}, nil
			case "alias":
				if len(req.History) == 0 {
					if len(req.Tools) != 1 || !strings.HasPrefix(req.Tools[0].Name, "branch_") {
						return llm.Turn{}, errors.New("missing nested branch")
					}
					return llm.Turn{Calls: []llm.Call{call("other", req.Tools[0].Name, `{"task":"test"}`)}}, nil
				}
				return llm.Turn{Text: "checked " + req.History[0].Results[0]}, nil
			case "sub":
				return llm.Turn{Text: req.Query}, nil
			}
			return llm.Turn{}, errors.New("unexpected role")
		})
		v := debug(t, s, c)
		workflowSQL(t, db, "UPDATE core_app_releases SET version_id=61 WHERE app_id=50")
		for range 5 {
			runStep(t, worker(s, "alias"))
		}
		got := snapshot(t, s, owner, v.RunID)
		if got.Answer != "checked A test" || len(got.Steps) != 5 || got.Steps[2].NodeID != "child.pinned" ||
			got.Steps[2].NodeRoleID != "child.reviewer" || got.Steps[2].Workflow.VersionID != "60" {
			t.Fatalf("alias lost workflow %+v", got)
		}
	})
	t.Run("checkpoint_downgrade", func(t *testing.T) {
		db := database(t)
		c := team(workflowFixture(t, db))
		c.Delegations[0].Trigger = "on_demand"
		c.Delegations[0].Workflows = []cfg.WorkflowBinding{bindWorkflow("gate", "validate", "60")}
		c = save(t, db, owner, c)
		s := agentService(t, db, func(llm.Request) (llm.Turn, error) {
			t.Error("downgraded checkpoint executed")
			return llm.Turn{}, harness.ErrInvalid
		})
		v := debug(t, s, c)
		var session model.AgentSession
		if err := db.Where("run_id=?", v.RunID).Take(&session).Error; err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(session.State, `"Schema":3`) {
			t.Fatal("old worker would accept explicit triggers")
		}
		workflowSQL(t, db, "UPDATE harness_sessions SET state=? WHERE run_id=?", strings.Replace(session.State, `"Schema":3`, `"Schema":2`, 1), v.RunID)
		if ok, err := worker(s, "bad").Once(t.Context()); !ok || !errors.Is(err, harness.ErrCheckpoint) {
			t.Fatalf("invalid schema accepted %v", err)
		}
		if got := snapshot(t, s, owner, v.RunID); got.ErrorCode != "invalid_checkpoint" {
			t.Fatalf("wrong checkpoint response %+v", got)
		}
	})
}
