package harnessconfig_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	wf "github.com/allotroper/floqex/api/app/services/workflowruntime"
)

func handoffChain() []cfg.WorkflowBinding {
	first, second := binding("one", "validate"), binding("two", "validate")
	first.PassedField, second.PassedField = "passed", "passed"
	first.Inputs["category"] = cfg.WorkflowInput{Source: "argument", Description: "提取合同类型"}
	second.Inputs["category"] = cfg.WorkflowInput{Source: "argument", Required: true}
	second.Inputs["details"] = cfg.WorkflowInput{Source: "step", StepID: first.ID, Field: "record"}
	second.FollowLatest = true
	return []cfg.WorkflowBinding{first, second}
}

func TestHarnessDelegationTriggers(t *testing.T) {
	db, s, d := setupWorkflow(t)
	path := "/apps/" + s.AppID + "/harness/draft"
	call := harnessHTTP(t)
	d.Roles = append(d.Roles, cfg.Role{ID: "editor", Name: "审校员"})
	d.Delegations = append(d.Delegations, cfg.Delegation{From: "root", To: "editor", Workflows: handoffChain()})
	var legacy cfg.Config
	call("PUT", path, d, http.StatusOK, &legacy)
	if legacy.Delegations[0].Automatic() || !legacy.Delegations[1].Automatic() {
		t.Fatal("legacy direct and workflow edges changed behavior")
	}
	legacy.Delegations[0].Trigger = "sequence"
	legacy.Delegations[1].Trigger = "on_demand"
	legacy.Delegations[1].Description = "需要审校时调用"
	call("PUT", path, legacy, http.StatusOK, nil)
	var saved cfg.Config
	call("GET", path, nil, http.StatusOK, &saved)
	verify := func(c cfg.Config, err error) {
		t.Helper()
		if err != nil || len(c.Delegations) != 2 || !c.Delegations[0].Automatic() || c.Delegations[1].Automatic() ||
			c.Delegations[1].Description != "需要审校时调用" || len(c.Delegations[1].Workflows) != 2 {
			t.Fatalf("lost trigger or chain on read: %v", err)
		}
	}
	verify(saved, nil)
	verify(cfg.Debug(db, s, saved.Revision))
	if _, err := cfg.Publish(db, s, saved.Revision); err != nil {
		t.Fatal(err)
	}
	for i := range saved.Delegations {
		older := saved
		older.Delegations = slices.Clone(saved.Delegations)
		older.Delegations[i].Trigger = ""
		call("PUT", path, older, http.StatusUnprocessableEntity, nil)
	}
	saved.Delegations[0].Trigger, saved.Delegations[1].Trigger = "on_demand", "sequence"
	saved.Delegations[1].Description = ""
	var changed cfg.Config
	call("PUT", path, saved, http.StatusOK, &changed)
	if changed.Delegations[0].Automatic() || !changed.Delegations[1].Automatic() || changed.Delegations[1].Description != "" {
		t.Fatal("explicit trigger switch was ignored")
	}
	released, _, err := cfg.Published(db, s)
	verify(released, err)
	if err := cfg.PinWorkflows(db, workspace, &released); err != nil || released.Delegations[1].Workflows[1].VersionID != "901" {
		t.Fatalf("did not pin optional workflow branch: %v", err)
	}

	changed.Delegations[1].Trigger = "unknown"
	call("PUT", path, changed, http.StatusUnprocessableEntity, nil)
	if err := cfg.PinWorkflows(db, workspace, &changed); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("pinned unknown trigger: %v", err)
	}
	raw, err := json.Marshal(changed)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE harness_drafts SET config=? WHERE app_id=?", string(raw), s.AppID)
	if _, err := cfg.Debug(db, s, changed.Revision); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("debug accepted unknown trigger: %v", err)
	}
	if _, err := cfg.Publish(db, s, changed.Revision); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("published unknown trigger: %v", err)
	}
	released, _, err = cfg.Published(db, s)
	verify(released, err)
}

func TestHarnessHandoffWorkflows(t *testing.T) {
	db, s, d := setupWorkflow(t)
	d.Delegations[0].Workflows = handoffChain()
	menu := binding("manual", "agent")
	menu.SourceBindingID, menu.FollowLatest = "two", true
	d.Workflows.Manual = []cfg.WorkflowBinding{menu}
	call := harnessHTTP(t)
	path := "/apps/" + s.AppID + "/harness/draft"
	var saved cfg.Config
	call("PUT", path, d, http.StatusOK, nil)
	call("GET", path, nil, http.StatusOK, &saved)
	chain := saved.Delegations[0].Workflows
	if len(chain) != 2 || chain[0].ID != "one" || chain[1].ID != "two" || chain[0].VersionID != "901" || chain[1].VersionID != "" ||
		chain[0].Inputs["category"] != d.Delegations[0].Workflows[0].Inputs["category"] || chain[1].Inputs["details"].StepID != "one" ||
		len(saved.Workflows.Manual) != 1 || saved.Workflows.Manual[0].SourceBindingID != "two" {
		t.Fatalf("handoff not preserved in saved draft: %+v", chain)
	}
	if _, err := cfg.Publish(db, s, saved.Revision); err != nil {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE core_app_releases SET version_id=902 WHERE app_id=801")
	catalog, err := cfg.WorkflowCatalog(db, s)
	if err != nil || len(catalog) != 2 || !catalog[0].Current || catalog[0].VersionID != "902" || catalog[1].Current || catalog[1].VersionID != "901" {
		t.Fatalf("pinned workflow missing from draft catalog: %+v %v", catalog, err)
	}
	// An older client can still send the same delegation, but cannot silently
	// change a validated handoff back into a direct delegate call.
	saved.Delegations[0].Workflows = nil
	if _, err = cfg.Save(db, s, saved); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("accepted omitted chain: %v", err)
	}
	saved.Delegations[0].Workflows = []cfg.WorkflowBinding{}
	call("PUT", path, saved, http.StatusUnprocessableEntity, nil)
	saved.Workflows.Manual = []cfg.WorkflowBinding{}
	var cleared cfg.Config
	call("PUT", path, saved, http.StatusOK, &cleared)
	if cleared.Delegations[0].Workflows == nil || len(cleared.Delegations[0].Workflows) != 0 || len(cleared.Workflows.Manual) != 0 {
		t.Fatal("explicit empty array did not clear handoff")
	}
	released, _, err := cfg.Published(db, s)
	if err != nil || len(released.Delegations[0].Workflows) != 2 {
		t.Fatalf("changed published chain: %v", err)
	}
	run := released
	if err = cfg.PinWorkflows(db, workspace, &run); err != nil {
		t.Fatal(err)
	}
	pinned := run.Delegations[0].Workflows
	if pinned[0].VersionID != "901" || pinned[1].VersionID != "902" || released.Delegations[0].Workflows[1].VersionID != "" ||
		len(run.Workflows.Manual) != 1 || run.Workflows.Manual[0].VersionID != "902" || released.Workflows.Manual[0].VersionID != "" {
		t.Fatal("handoff versions pinned incorrectly, or mutated release")
	}
	args := cfg.HandoffArguments(pinned, map[string]wf.Spec{"901": catalog[1].Spec, "902": catalog[0].Spec})
	if !slices.Equal(args, []wf.Field{{Name: "category", Type: "string", Required: true}}) {
		t.Fatalf("expected one required upstream field without constants, step outputs or private default: %+v", args)
	}
	exec(t, db, "UPDATE core_app_releases SET enabled=false WHERE app_id=801")
	if err = cfg.PinWorkflows(db, workspace, &released); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("accepted disabled workflow on handoff: %v", err)
	}
}

func TestHarnessHandoffValidation(t *testing.T) {
	db, s, d := setupWorkflow(t)
	changed := strings.Replace(workflowSnapshot, `"name":"details","type":"object"`, `"name":"details","type":"string"`, 1)
	exec(t, db, "UPDATE core_app_versions SET snapshot=? WHERE id=902", changed)
	other := binding("other", "reference")
	other.VersionID = "902"
	other.Inputs["details"] = cfg.WorkflowInput{Source: "argument"}
	for name, edit := range map[string]func(*cfg.Config, []cfg.WorkflowBinding){
		"invalid_trigger": func(c *cfg.Config, _ []cfg.WorkflowBinding) {
			c.Delegations[1].Trigger = "tool"
		},
		"invalid_description": func(c *cfg.Config, _ []cfg.WorkflowBinding) {
			c.Delegations[1].Description = "说明\x00"
		},
		"long_description": func(c *cfg.Config, _ []cfg.WorkflowBinding) {
			c.Delegations[1].Description = strings.Repeat("字", 4097)
		},
		"duplicate_edge": func(c *cfg.Config, _ []cfg.WorkflowBinding) {
			c.Delegations = append(c.Delegations, cfg.Delegation{From: "root", To: "research"})
		},
		"other_workspace": func(_ *cfg.Config, list []cfg.WorkflowBinding) { list[0].AppID = "802" },
		"other_version":   func(_ *cfg.Config, list []cfg.WorkflowBinding) { list[0].VersionID = "903" },
		"role_collision": func(c *cfg.Config, _ []cfg.WorkflowBinding) {
			c.RootRole.Workflows.Pre = []cfg.WorkflowBinding{binding("one", "context")}
		},
		"optional_gate": func(_ *cfg.Config, list []cfg.WorkflowBinding) { list[1].Optional = true },
		"non_boolean":   func(_ *cfg.Config, list []cfg.WorkflowBinding) { list[1].PassedField = "reason" },
		"fixed_text": func(_ *cfg.Config, list []cfg.WorkflowBinding) {
			list[0].Inputs["text"] = cfg.WorkflowInput{Source: "constant", Value: "ok"}
		},
		"future": func(_ *cfg.Config, list []cfg.WorkflowBinding) { slices.Reverse(list) },
		"role_result": func(c *cfg.Config, list []cfg.WorkflowBinding) {
			c.RootRole.Workflows.Pre = []cfg.WorkflowBinding{binding("before", "context")}
			list[0].Inputs["details"] = cfg.WorkflowInput{Source: "step", StepID: "before", Field: "record"}
		},
		"sibling_result": func(c *cfg.Config, _ []cfg.WorkflowBinding) {
			sibling := binding("sibling", "context")
			sibling.Inputs["details"] = cfg.WorkflowInput{Source: "step", StepID: "one", Field: "record"}
			c.Delegations[1].Workflows = []cfg.WorkflowBinding{sibling}
		},
		"same_edge_type_conflict": func(c *cfg.Config, list []cfg.WorkflowBinding) {
			list[0].Inputs["details"] = cfg.WorkflowInput{Source: "argument"}
			c.Delegations[0].Workflows = append(list, other)
		},
		"on_demand_type_conflict": func(c *cfg.Config, list []cfg.WorkflowBinding) {
			list[0].Inputs["details"] = cfg.WorkflowInput{Source: "argument"}
			c.Delegations[0].Trigger = "on_demand"
			c.Delegations[0].Workflows = append(list, other)
		},
		"same_source_type_conflict": func(c *cfg.Config, list []cfg.WorkflowBinding) {
			list[0].Inputs["details"] = cfg.WorkflowInput{Source: "argument"}
			c.Delegations[1].Workflows = []cfg.WorkflowBinding{other}
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := configured(d)
			c.Roles = append(c.Roles, cfg.Role{ID: "audit", Name: "审核"})
			c.Delegations[0].Workflows = handoffChain()
			c.Delegations = append(c.Delegations, cfg.Delegation{From: "root", To: "audit"})
			edit(&c, c.Delegations[0].Workflows)
			if _, err := cfg.Save(db, s, c); !errors.Is(err, cfg.ErrInvalid) || strings.HasSuffix(name, "type_conflict") && !strings.Contains(err.Error(), "details") {
				t.Fatalf("expected handoff validation error, got %v", err)
			}
			if c.Delegations[0].Workflows[0].Name != "" {
				t.Fatal("failed validation changed caller's binding")
			}
		})
	}
	// A downstream role can independently define the same output key.
	d.Roles = append(d.Roles, cfg.Role{ID: "audit", Name: "审核"})
	d.Delegations[0].Workflows = handoffChain()
	d.Delegations[0].Workflows[0].Inputs["details"] = cfg.WorkflowInput{Source: "argument"}
	d.Delegations = append(d.Delegations, cfg.Delegation{From: "research", To: "audit", Workflows: []cfg.WorkflowBinding{other}})
	saved, err := cfg.Save(db, s, d)
	if err != nil {
		t.Fatalf("unrelated role's outputs conflicted: %v", err)
	}
	// Each on-demand call supplies its own values, even with a common parent.
	saved.Delegations[1].From = "root"
	for _, pair := range [][2]string{{"sequence", "on_demand"}, {"on_demand", "sequence"}, {"on_demand", "on_demand"}} {
		saved.Delegations[0].Trigger, saved.Delegations[1].Trigger = pair[0], pair[1]
		saved, err = cfg.Save(db, s, saved)
		if err != nil {
			t.Fatalf("independent argument scopes conflicted for %v: %v", pair, err)
		}
		if _, err = cfg.Publish(db, s, saved.Revision); err != nil {
			t.Fatal(err)
		}
	}
	saved.Delegations[0].Trigger, saved.Delegations[1].Trigger = "sequence", "sequence"
	if _, err := cfg.Save(db, s, saved); !errors.Is(err, cfg.ErrInvalid) || !strings.Contains(err.Error(), "details") {
		t.Fatalf("conflicting automatic branch schemas accepted: %v", err)
	}
}
