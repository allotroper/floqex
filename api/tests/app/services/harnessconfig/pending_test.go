package harnessconfig_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
)

func TestHarnessPendingNodes(t *testing.T) {
	db, s, draft := setupWorkflow(t)
	call := harnessHTTP(t)
	app := "/apps/" + s.AppID
	path := app + "/harness/draft"
	blocked := func(c cfg.Config, node string) {
		t.Helper()
		rev := c.Revision
		if _, err := cfg.Debug(db, s, rev); !errors.Is(err, cfg.ErrUnconnected) || !strings.Contains(err.Error(), node) {
			t.Fatalf("debug should identify %s: %v", node, err)
		}
		if err := cfg.PinWorkflows(db, workspace, &c); !errors.Is(err, cfg.ErrUnconnected) {
			t.Fatalf("unconnected graph pinned: %v", err)
		}
		for _, suffix := range []string{"/harness/debug-runs", "/release"} {
			body := map[string]any{"draft_revision": rev}
			if suffix == "/harness/debug-runs" {
				body["query"], body["request_id"] = "check", "check-unconnected"
			}
			result := call("POST", app+suffix, body, http.StatusUnprocessableEntity, nil)
			if !strings.Contains(result, node) || !strings.Contains(result, "未连接") {
				t.Fatalf("no unconnected node name: %s", result)
			}
		}
		var count int64
		for _, table := range []string{"harness_runs", "core_app_versions", "core_app_releases"} {
			if err := db.Table(table).Where("app_id = ?", s.AppID).Count(&count).Error; err != nil || count != 0 {
				t.Fatalf("%s persisted after validation failure: %d, %v", table, count, err)
			}
		}
	}
	draft.EndDetached = new(true)
	draft.Layout["terminal:end"] = cfg.Position{X: 710, Y: 311}
	var open cfg.Config
	call("PUT", path, draft, http.StatusOK, nil)
	call("GET", path, nil, http.StatusOK, &open)
	if open.EndDetached == nil || !*open.EndDetached || open.Layout["terminal:end"] != draft.Layout["terminal:end"] {
		t.Fatal("detached end and position missing after reload")
	}
	blocked(open, "结束节点")
	legacy := open
	legacy.EndDetached = nil
	call("PUT", path, legacy, http.StatusUnprocessableEntity, nil)
	post := []cfg.WorkflowBinding{binding("delivery", "keep")}
	conflict := open
	conflict.Workflows.Post = post
	call("PUT", path, conflict, http.StatusUnprocessableEntity, nil)
	conflict = open
	conflict.RootRole.Workflows.Post = post
	call("PUT", path, conflict, http.StatusUnprocessableEntity, nil)
	open.PendingWorkflows = []cfg.PendingWorkflow{{To: "end", Workflows: post}}
	var joining cfg.Config
	call("PUT", path, open, http.StatusOK, &joining)
	blocked(joining, "结束节点")
	joining.EndDetached = new(false)
	joining.Workflows.Post = joining.PendingWorkflows[0].Workflows
	joining.PendingWorkflows = []cfg.PendingWorkflow{}
	var connected cfg.Config
	call("PUT", path, joining, http.StatusOK, &connected)
	if connected.EndDetached == nil || *connected.EndDetached || len(connected.Workflows.Post) != 1 {
		t.Fatal("explicitly reconnected end did not round trip")
	}
	if _, err := cfg.Debug(db, s, connected.Revision); err != nil {
		t.Fatal(err)
	}
	draft = connected
	draft.Workflows.Post = []cfg.WorkflowBinding{}
	draft.EndDetached = nil
	draft.Delegations = []cfg.Delegation{}
	draft.RootRole.ProviderID, draft.RootRole.ModelID = "", ""
	var detached cfg.Config
	call("PUT", path, draft, http.StatusOK, nil)
	call("GET", path, nil, http.StatusOK, &detached)
	if len(detached.Roles) != 1 || len(detached.Delegations) != 0 {
		t.Fatal("saving an unattached role changed the graph")
	}
	blocked(detached, "Research")

	detached.RootRole.ProviderID, detached.RootRole.ModelID = "31", "41"
	detached.Roles = append(detached.Roles, cfg.Role{ID: "review", Name: "审核"})
	detached.Delegations = []cfg.Delegation{{From: "research", To: "review"}}
	saved, err := cfg.Save(db, s, detached)
	if err != nil {
		t.Fatal(err)
	}
	blocked(saved, "Research")
	bad := saved
	bad.Delegations = append(bad.Delegations, cfg.Delegation{From: "review", To: "research"})
	if _, err = cfg.Save(db, s, bad); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("detached cycle accepted: %v", err)
	}
	bad = saved
	bad.Roles = append(bad.Roles, cfg.Role{ID: "next", Name: "下游"})
	bad.Delegations = append(bad.Delegations, cfg.Delegation{From: "review", To: "next"})
	bad.Limits.MaxDepth = 1
	if _, err = cfg.Save(db, s, bad); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("over-depth detached path accepted: %v", err)
	}
	saved.Delegations = append(saved.Delegations, cfg.Delegation{From: "root", To: "research"})
	saved.PendingWorkflows = []cfg.PendingWorkflow{
		{Workflows: []cfg.WorkflowBinding{{ID: "one", AppID: "801", Name: "订单检查"}}},
	}
	saved.Layout["binding:one"] = cfg.Position{X: 146, Y: 348}
	var pending cfg.Config
	call("PUT", path, saved, http.StatusOK, nil)
	call("GET", path, nil, http.StatusOK, &pending)
	if len(pending.PendingWorkflows) != 1 || pending.PendingWorkflows[0].Workflows[0].VersionID != "901" ||
		pending.Layout["binding:one"] != saved.Layout["binding:one"] {
		t.Fatal("pending workflow, pinned version or layout missing")
	}
	blocked(pending, "订单检查")
	exec(t, db, "UPDATE core_app_releases SET version_id=902 WHERE app_id=801")
	catalog, err := cfg.WorkflowCatalog(db, s)
	if err != nil || len(catalog) != 2 || catalog[1].VersionID != "901" || catalog[1].Current {
		t.Fatalf("unconnected pinned workflow lost from catalog: %v", err)
	}
	exec(t, db, "UPDATE core_app_releases SET version_id=901 WHERE app_id=801")
	omitted := pending
	omitted.PendingWorkflows = nil
	omitted.Layout = nil
	call("PUT", path, omitted, http.StatusUnprocessableEntity, nil)

	// Disconnecting the middle of a path must preserve both fragments
	// and their parameter references until the author reconnects them.
	rows := handoffChain()
	rows[0].Name, rows[1].Name = "订单检查", "权限检查"
	pending.PendingWorkflows = []cfg.PendingWorkflow{
		{To: "role:research", Workflows: rows[1:]},
		{From: "role:root", Trigger: "on_demand", Description: "需要时检查订单", Workflows: rows[:1]},
	}
	split, err := cfg.Save(db, s, pending)
	if err != nil || rows[0].VersionID != "" || split.PendingWorkflows[1].Workflows[0].VersionID != "901" {
		t.Fatalf("split should only pin the saved copy: %v", err)
	}
	blocked(split, "权限检查")
	var retained cfg.Config
	call("GET", path, nil, http.StatusOK, &retained)
	if retained.PendingWorkflows[1].Trigger != "on_demand" || retained.PendingWorkflows[1].Description != "需要时检查订单" {
		t.Fatal("pending trigger or description missing")
	}
	retained.PendingWorkflows[1].Trigger = ""
	call("PUT", path, retained, http.StatusUnprocessableEntity, nil)
	split.PendingWorkflows = []cfg.PendingWorkflow{{From: "role:root", Trigger: "on_demand", Description: "需要时检查订单", Workflows: rows}}
	var half cfg.Config
	call("PUT", path, split, http.StatusOK, &half)
	blocked(half, "权限检查")
	chain := half.PendingWorkflows[0].Workflows
	if len(chain) != 2 || chain[1].Inputs["details"].StepID != "one" || !chain[1].Inputs["category"].Required ||
		chain[0].Inputs["category"].Description != "提取合同类型" || !chain[1].FollowLatest {
		t.Fatal("pending sequence lost mappings or version settings")
	}
	half.Delegations[1].Trigger = half.PendingWorkflows[0].Trigger
	half.Delegations[1].Description = half.PendingWorkflows[0].Description
	half.PendingWorkflows = []cfg.PendingWorkflow{}
	half.Delegations[1].Workflows = chain[1:]
	half.Layout = nil
	call("PUT", path, half, http.StatusUnprocessableEntity, nil)
	half.Delegations[1].Workflows = chain
	half.Layout = saved.Layout
	half.Delegations[1].Trigger = ""
	call("PUT", path, half, http.StatusUnprocessableEntity, nil)
	half.Delegations[1].Trigger = "on_demand"
	var ready cfg.Config
	call("PUT", path, half, http.StatusOK, &ready)
	if ready.PendingWorkflows == nil || len(ready.PendingWorkflows) != 0 {
		t.Fatal("explicit clear of pending list was lost")
	}
	if _, err := cfg.Debug(db, s, ready.Revision); err != nil {
		t.Fatal(err)
	}
	call("POST", app+"/release", map[string]any{"draft_revision": ready.Revision}, http.StatusOK, nil)
	// A stale editor must not lose an on-demand trigger when splitting the
	// first workflow off a saved delegation.
	stale := ready
	stale.Delegations = ready.Delegations[:1]
	stale.PendingWorkflows = []cfg.PendingWorkflow{{From: "role:root", Workflows: chain}}
	call("PUT", path, stale, http.StatusUnprocessableEntity, nil)
	ready.PendingWorkflows = []cfg.PendingWorkflow{{From: "start", Workflows: []cfg.WorkflowBinding{binding("begin", "context")}},
		{To: "end", Workflows: []cfg.WorkflowBinding{binding("last", "keep")}}}
	resumed, err := cfg.Save(db, s, ready)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cfg.Publish(db, s, resumed.Revision); !errors.Is(err, cfg.ErrUnconnected) {
		t.Fatalf("published incomplete draft: %v", err)
	}
	published, _, err := cfg.Published(db, s)
	if err != nil || len(published.PendingWorkflows) != 0 || published.Revision != ready.Revision || len(published.Delegations[1].Workflows) != 2 {
		t.Fatalf("failed republish altered last snapshot: %v", err)
	}

	for name, mutate := range map[string]func(*cfg.Config, *cfg.PendingWorkflow){
		"invalid_trigger":     func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.Trigger = "manual" },
		"invalid_description": func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.Description = "a\x00" },
		"on_demand_start":     func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.From, p.Trigger = "start", "on_demand" },
		"on_demand_end":       func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.To, p.Trigger = "end", "on_demand" },
		"unknown_role":        func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.From = "role:missing" },
		"unqualified_role":    func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.To = "research" },
		"from_end":            func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.From = "end" },
		"to_start":            func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.To = "start" },
		"closed":              func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.From, p.To = "role:root", "role:research" },
		"empty":               func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.Workflows = nil },
		"long":                func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.Workflows = make([]cfg.WorkflowBinding, 65) },
		"total": func(c *cfg.Config, _ *cfg.PendingWorkflow) {
			for i := range 256 {
				c.PendingWorkflows = append(c.PendingWorkflows, cfg.PendingWorkflow{Workflows: []cfg.WorkflowBinding{binding(fmt.Sprintf("wf%d", i), "")}})
			}
		},
		"duplicate_connected": func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.Workflows[0].ID = "one" },
		"duplicate_pending":   func(c *cfg.Config, p *cfg.PendingWorkflow) { c.PendingWorkflows = append(c.PendingWorkflows, *p) },
		"other_space":         func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.Workflows[0].AppID = "802" },
		"other_version":       func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.Workflows[0].VersionID = "903" },
		"unpublished":         func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.Workflows[0].AppID = "803" },
		"unknown_source": func(_ *cfg.Config, p *cfg.PendingWorkflow) {
			p.Workflows[0].Inputs["flag"] = cfg.WorkflowInput{Source: "unknown"}
		},
		"identity": func(_ *cfg.Config, p *cfg.PendingWorkflow) {
			p.Workflows[0].Inputs["conversation_id"] = cfg.WorkflowInput{Source: "argument"}
		},
		"grants": func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.Workflows[0].RoleIDs = []string{"root"} },
		"manual": func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.Workflows[0].Mode = "direct" },
		"switch": func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.Workflows[0].AllowSwitch = true },
		"reuse":  func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.Workflows[0].ReuseFrom = "one" },
		"tool":   func(_ *cfg.Config, p *cfg.PendingWorkflow) { p.Workflows[0].Mode = "tool" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := resumed
			bad.PendingWorkflows = []cfg.PendingWorkflow{{Workflows: []cfg.WorkflowBinding{binding("candidate", "")}}}
			mutate(&bad, &bad.PendingWorkflows[0])
			if _, err := cfg.Save(db, s, bad); !errors.Is(err, cfg.ErrInvalid) {
				t.Fatalf("invalid pending workflow accepted: %v", err)
			}
		})
	}
	read, err := cfg.Get(db, s)
	if err != nil || read.Revision != resumed.Revision || len(read.PendingWorkflows) != 2 {
		t.Fatalf("invalid draft edit persisted: %v", err)
	}
	// Even a malformed historical snapshot cannot be used to start a run.
	published.EndDetached = new(true)
	raw, err := json.Marshal(published)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE core_app_versions SET snapshot=? WHERE app_id=?", string(raw), s.AppID)
	if _, _, err := cfg.Published(db, s); !errors.Is(err, cfg.ErrUnconnected) || !strings.Contains(err.Error(), "结束节点") {
		t.Fatalf("historical disconnected end accepted: %v", err)
	}
}
