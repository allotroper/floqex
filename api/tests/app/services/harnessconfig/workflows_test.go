package harnessconfig_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	agent "github.com/allotroper/floqex/api/app/http/controllers/api/v1/agent"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/app"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const workflowSnapshot = `{"workflow":{"workflow_id":"900","graph":{
	"nodes":[
		{"id":"start","slug":"start","inputs":{"data":[
			{"name":"text","type":"string"},
			{"name":"conversation_id","type":"string"},
			{"name":"flag","type":"bool","required":true},
			{"name":"limit","type":"int","required":true,"value":3},
			{"name":"details","type":"object"},
			{"name":"category","type":"string","value":"private-default"}
		]}},
		{"id":"answer","slug":"output_message","inputs":{"data":[{"name":"output","type":"string","value":"private-answer"}]},
		 "return_fields":[{"name":"passed","type":"bool","source":"constant","value":true},
		  {"name":"reason","type":"string","source":"constant","value":"private-reason"},
		  {"name":"record","type":"object","source":"constant","value":{"n":1}}]}
	],"edges":[{"from_node_id":"start","to_node_id":"answer"}]}}}`

func setupWorkflow(t *testing.T) (*gorm.DB, harness.Scope, cfg.Config) {
	t.Helper()
	db, s, d := setup(t)
	exec(t, db, "INSERT INTO core_apps(id,workspace_id,user_id,name,mode) VALUES (801,?,21,'检查','workflow'), (802,12,23,'其他空间','workflow'), (803,?,21,'未发布','workflow')", workspace, workspace)
	exec(t, db, "INSERT INTO core_app_versions(id,workspace_id,app_id,mode,snapshot) VALUES (901,?,801,'workflow',?),(902,?,801,'workflow',?),(903,12,802,'workflow',?)", workspace, workflowSnapshot, workspace, workflowSnapshot, workflowSnapshot)
	exec(t, db, "INSERT INTO core_app_releases(id,workspace_id,app_id,mode,enabled,version_id,override_configs) VALUES (701,?,801,'',1,901,?),(702,12,802,'workflow',1,903,?)", workspace, workflowSnapshot, workflowSnapshot)
	return db, s, configured(d)
}

func binding(id, mode string) cfg.WorkflowBinding {
	return cfg.WorkflowBinding{ID: id, AppID: "801", Mode: mode, Inputs: map[string]cfg.WorkflowInput{
		"flag":  {Source: "constant", Value: false},
		"limit": {Source: "constant", Value: 0},
	}}
}

func TestHarnessNodeIDs(t *testing.T) {
	db, s, d := setupWorkflow(t)
	path := "/apps/" + s.AppID + "/harness/draft"
	call := harnessHTTP(t)
	d.Roles[0].PublicID = new("writer")
	d.Delegations[0].Workflows = handoffChain()
	d.Delegations[0].Workflows[0].PublicID = new("check")
	d.Workflows.Pre = []cfg.WorkflowBinding{binding("prepare", "reference")}
	menu := binding("menu", "agent")
	menu.SourceBindingID = "one"
	d.Workflows.Manual = []cfg.WorkflowBinding{menu}
	for _, id := range []string{"root", "start", "end", "writer", "check", "two", "a.b", "中", strings.Repeat("x", 65)} {
		d.Workflows.Pre[0].PublicID = new(id)
		call("PUT", path, d, http.StatusUnprocessableEntity, nil)
	}
	d.Workflows.Pre[0].PublicID = new(strings.Repeat("x", 64))
	for _, id := range []string{"writer", "two", "start"} {
		item := binding("pending", "context")
		item.PublicID = new(id)
		d.PendingWorkflows = []cfg.PendingWorkflow{{Workflows: []cfg.WorkflowBinding{item}}}
		call("PUT", path, d, http.StatusUnprocessableEntity, nil)
	}
	d.PendingWorkflows = nil
	d.Roles[0].PublicID = new("check")
	call("PUT", path, d, http.StatusUnprocessableEntity, nil)
	d.Roles[0].PublicID = new("Check") // Node IDs are case sensitive.
	var saved cfg.Config
	raw := call("PUT", path, d, http.StatusOK, &saved)
	if !strings.Contains(raw, `"node_id":"check"`) || saved.Workflows.Manual[0].OutputID() != "check" ||
		saved.Delegations[0].Workflows[1].Inputs["details"].StepID != "one" || saved.Delegations[0].To != "research" {
		t.Fatal("renaming a workflow changed references or lost the linked manual identity")
	}
	if _, err := cfg.Publish(db, s, saved.Revision); err != nil {
		t.Fatal(err)
	}
	// Moving a card with an omitted ID preserves its public name. The manual
	// invocation follows the source, even if the client has a stale alias.
	saved.Delegations[0].Workflows[0].PublicID = nil
	saved.Workflows.Manual[0].PublicID = new("obsolete")
	saved.PendingWorkflows = []cfg.PendingWorkflow{{From: "role:root", Workflows: saved.Delegations[0].Workflows}}
	saved.Delegations[0].Workflows = []cfg.WorkflowBinding{}
	var moved cfg.Config
	call("PUT", path, saved, http.StatusOK, &moved)
	if moved.PendingWorkflows[0].Workflows[0].OutputID() != "check" || moved.Workflows.Manual[0].OutputID() != "check" {
		t.Fatal("moving a card lost its ID")
	}
	moved.PendingWorkflows[0].Workflows[0].PublicID = new("")
	var reset cfg.Config
	call("PUT", path, moved, http.StatusOK, &reset)
	if reset.PendingWorkflows[0].Workflows[0].OutputID() != "one" || reset.Workflows.Manual[0].OutputID() != "one" {
		t.Fatal("explicit reset did not update the node and its linked manual entry")
	}
	published, _, err := cfg.Published(db, s)
	if err != nil || published.Delegations[0].Workflows[0].OutputID() != "check" {
		t.Fatalf("workflow alias missing from the immutable snapshot: %v", err)
	}
	invalid := published
	invalid.Workflows.Pre = slices.Clone(published.Workflows.Pre)
	invalid.Workflows.Pre[0].PublicID = new("check")
	if err := cfg.PinWorkflows(db, workspace, &invalid); !errors.Is(err, cfg.ErrInvalid) || !strings.Contains(err.Error(), "节点 ID") {
		t.Fatalf("pinning accepted duplicate node IDs: %v", err)
	}
	published.Workflows.Manual[0].PublicID = nil
	if err = cfg.PinWorkflows(db, workspace, &published); err != nil || published.Workflows.Manual[0].OutputID() != "check" {
		t.Fatalf("pinning did not resolve the manual source identity: %v", err)
	}
}

func TestHarnessWorkflowBindingLifecycle(t *testing.T) {
	db, s, d := setupWorkflow(t)
	pre := binding("extract", "reference")
	child := binding("child", "context")
	rule := binding("rule", "validate")
	rule.PassedField = "passed"
	rule.Inputs["details"] = cfg.WorkflowInput{Source: "step", StepID: pre.ID, Field: "record"}
	review := binding("audit", "review")
	review.PassedField, review.ReasonField = "passed", "reason"
	review.Inputs["text"] = cfg.WorkflowInput{Source: "current"}
	d.Workflows.Pre = []cfg.WorkflowBinding{pre}
	d.RootRole.Workflows.Pre = []cfg.WorkflowBinding{rule}
	d.Roles[0].Workflows.Pre = []cfg.WorkflowBinding{child}
	d.Workflows.Post = []cfg.WorkflowBinding{binding("rewrite", "replace"), review, binding("archive", "keep")}
	saved, err := cfg.Save(db, s, d)
	if err != nil || saved.Workflows.Pre[0].VersionID != "901" || d.Workflows.Pre[0].VersionID != "" {
		t.Fatalf("save should only pin the saved copy: %v", err)
	}
	if _, err := cfg.Publish(db, s, saved.Revision); err != nil {
		t.Fatal(err)
	}
	read, err := cfg.Get(db, s)
	if err != nil || read.Workflows.Pre[0].Inputs["flag"].Value != false || read.Workflows.Pre[0].Inputs["limit"].Value != float64(0) {
		t.Fatalf("typed constants lost: %v", err)
	}
	without := read
	without.Workflows.Post = nil
	if _, err := cfg.Save(db, s, without); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("omitted team post silently discarded audit: %v", err)
	}
	without = read
	without.RootRole.Workflows = cfg.WorkflowSet{}
	if _, err := cfg.Save(db, s, without); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("omitted role bindings: %v", err)
	}
	read.Workflows.Post = []cfg.WorkflowBinding{}
	// Marshal through HTTP so that clearing cannot be lost to omitempty.
	var updated cfg.Config
	harnessHTTP(t)("PUT", "/apps/"+s.AppID+"/harness/draft", read, http.StatusOK, &updated)
	if len(updated.Workflows.Post) != 0 || updated.Revision != read.Revision+1 {
		t.Fatal("explicit empty array did not clear stage")
	}
	c, _, err := cfg.Published(db, s)
	if err != nil || len(c.Workflows.Post) != 3 {
		t.Fatalf("draft changed snapshot: %v", err)
	}
}

func TestHarnessWorkflowBindingValidation(t *testing.T) {
	db, s, d := setupWorkflow(t)
	exec(t, db, "INSERT INTO core_apps(id,workspace_id,user_id,name,mode) VALUES (804,?,21,'另一个工作流','workflow')", workspace)
	exec(t, db, "INSERT INTO core_app_versions(id,workspace_id,app_id,mode,snapshot) VALUES (905,?,804,'workflow',?)", workspace, workflowSnapshot)
	exec(t, db, "INSERT INTO core_app_releases(id,workspace_id,app_id,mode,enabled,version_id,override_configs) VALUES (704,?,804,'workflow',1,905,?)", workspace, workflowSnapshot)
	menu := binding("open", "agent")
	menu.SourceBindingID = "one"
	for name, edit := range map[string]func(*cfg.Config){
		"other_workspace":  func(c *cfg.Config) { c.Workflows.Pre[0].AppID = "802" },
		"other_version":    func(c *cfg.Config) { c.Workflows.Pre[0].VersionID = "903" },
		"unpublished":      func(c *cfg.Config) { c.Workflows.Pre[0].AppID = "803" },
		"ambiguous_pin":    func(c *cfg.Config) { c.Workflows.Pre[0].VersionID = "901"; c.Workflows.Pre[0].FollowLatest = true },
		"missing_required": func(c *cfg.Config) { delete(c.Workflows.Pre[0].Inputs, "flag") },
		"identity":         func(c *cfg.Config) { c.Workflows.Pre[0].Inputs["conversation_id"] = cfg.WorkflowInput{Source: "task"} },
		"wrong_constant": func(c *cfg.Config) {
			c.Workflows.Pre[0].Inputs["flag"] = cfg.WorkflowInput{Source: "constant", Value: "false"}
		},
		"wrong_reference": func(c *cfg.Config) {
			c.RootRole.Workflows.Pre[0].Inputs["flag"] = cfg.WorkflowInput{Source: "step", StepID: "one", Field: "reason"}
		},
		"internal_field": func(c *cfg.Config) {
			c.RootRole.Workflows.Pre[0].Inputs["text"] = cfg.WorkflowInput{Source: "step", StepID: "one", Field: "secret"}
		},
		"future": func(c *cfg.Config) {
			c.Workflows.Pre[0].Inputs["text"] = cfg.WorkflowInput{Source: "step", StepID: "two"}
		},
		"wrong_scope": func(c *cfg.Config) {
			c.Roles[0].Workflows.Pre = []cfg.WorkflowBinding{binding("child", "replace")}
			c.Roles[0].Workflows.Pre[0].Inputs["text"] = cfg.WorkflowInput{Source: "step", StepID: "one"}
		},
		"untrusted_input": func(c *cfg.Config) { c.Workflows.Pre[0].Inputs["text"] = cfg.WorkflowInput{Source: "argument"} },
		"optional_review": func(c *cfg.Config) { c.Workflows.Post[0].Optional = true },
		"team_rewrite_after_role_review": func(c *cfg.Config) {
			c.RootRole.Workflows.Post = c.Workflows.Post
			c.Workflows.Post = []cfg.WorkflowBinding{binding("extra", "append")}
		},
		"optional_direct": func(c *cfg.Config) {
			b := binding("menu", "direct")
			b.Optional = true
			c.Workflows.Manual = []cfg.WorkflowBinding{b}
		},
		"optional_validation": func(c *cfg.Config) {
			b := &c.Workflows.Pre[0]
			b.Mode = "validate"
			b.PassedField = "passed"
			b.Optional = true
		},
		"wrong_decision_type": func(c *cfg.Config) { c.Workflows.Post[0].PassedField = "reason" },
		"review_bypass": func(c *cfg.Config) {
			c.Workflows.Post[0].Inputs["text"] = cfg.WorkflowInput{Source: "constant", Value: "unrelated"}
		},
		"append_after_review": func(c *cfg.Config) { c.Workflows.Post = append(c.Workflows.Post, binding("next", "append")) },
		"duplicate_id":        func(c *cfg.Config) { c.RootRole.Workflows.Pre[0].ID = "one" },
		"tools_duplicate": func(c *cfg.Config) {
			c.RootRole.Workflows.Tools = []cfg.WorkflowBinding{binding("a", ""), binding("b", "")}
		},
		"shared_unassigned": func(c *cfg.Config) { c.Workflows.Tools = []cfg.WorkflowBinding{binding("a", "")} },
		"unknown_member": func(c *cfg.Config) {
			a := binding("a", "")
			a.RoleIDs = []string{"no-such-role"}
			c.Workflows.Tools = []cfg.WorkflowBinding{a}
		},
		"role_menu":           func(c *cfg.Config) { c.RootRole.Workflows.Manual = []cfg.WorkflowBinding{binding("user", "agent")} },
		"source_on_nonmanual": func(c *cfg.Config) { c.RootRole.Workflows.Pre[0].SourceBindingID = "one" },
		"missing_source": func(c *cfg.Config) {
			c.Workflows.Manual = []cfg.WorkflowBinding{menu}
			c.Workflows.Manual[0].SourceBindingID = "missing"
		},
		"manual_source": func(c *cfg.Config) {
			c.Workflows.Manual = []cfg.WorkflowBinding{binding("other", "direct"), menu}
			c.Workflows.Manual[1].SourceBindingID = "other"
		},
		"duplicate_source": func(c *cfg.Config) {
			c.Workflows.Manual = []cfg.WorkflowBinding{menu, menu}
			c.Workflows.Manual[1].ID = "second"
		},
		"source_app": func(c *cfg.Config) {
			c.Workflows.Manual = []cfg.WorkflowBinding{menu}
			c.Workflows.Manual[0].AppID = "804"
			c.Workflows.Manual[0].FollowLatest = true
			c.Workflows.Pre[0].FollowLatest = true
		},
		"source_version": func(c *cfg.Config) {
			c.Workflows.Manual = []cfg.WorkflowBinding{menu}
			c.Workflows.Pre[0].VersionID = "902"
		},
		"source_strategy": func(c *cfg.Config) {
			c.Workflows.Manual = []cfg.WorkflowBinding{menu}
			c.Workflows.Pre[0].FollowLatest = true
		},
		"reuse_post": func(c *cfg.Config) {
			manual := binding("m", "agent")
			manual.ReuseFrom = "review"
			c.Workflows.Manual = []cfg.WorkflowBinding{manual}
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := configured(d)
			c.Workflows.Pre = []cfg.WorkflowBinding{binding("one", "reference")}
			c.RootRole.Workflows.Pre = []cfg.WorkflowBinding{binding("two", "context")}
			audit := binding("review", "review")
			audit.PassedField = "passed"
			c.Workflows.Post = []cfg.WorkflowBinding{audit}
			edit(&c)
			if _, err := cfg.Save(db, s, c); !errors.Is(err, cfg.ErrInvalid) {
				t.Fatalf("unsafe configuration accepted or wrong error: %v", err)
			}
		})
	}
	current, err := cfg.Get(db, s)
	if err != nil || current.Revision != d.Revision {
		t.Fatalf("failed edit persisted: %v", err)
	}
}

func TestHarnessWorkflowArgumentPolicy(t *testing.T) {
	db, s, d := setupWorkflow(t)
	for name, tc := range map[string]struct {
		stage string
		input cfg.WorkflowInput
	}{
		"manual":      {"manual", cfg.WorkflowInput{Source: "argument", Required: true}},
		"pre":         {"pre", cfg.WorkflowInput{Source: "current", Description: "请填写"}},
		"auto_mapped": {"tool", cfg.WorkflowInput{Source: "constant", Value: "fixed", Required: true}},
		"long":        {"tool", cfg.WorkflowInput{Source: "argument", Description: strings.Repeat("字", 513)}},
		"nul":         {"tool", cfg.WorkflowInput{Source: "argument", Description: "n\x00"}},
	} {
		t.Run(name, func(t *testing.T) {
			c := d
			b := binding("one", "tool")
			b.Inputs["category"] = tc.input
			switch tc.stage {
			case "manual":
				b.Mode = "agent"
				c.Workflows.Manual = []cfg.WorkflowBinding{b}
			case "pre":
				b.Mode = "context"
				c.Workflows.Pre = []cfg.WorkflowBinding{b}
			default:
				c.RootRole.Workflows.Tools = []cfg.WorkflowBinding{b}
			}
			if _, err := cfg.Save(db, s, c); !errors.Is(err, cfg.ErrInvalid) || !strings.Contains(err.Error(), "category") {
				t.Fatalf("expected field-specific validation error, got %v", err)
			}
		})
	}
	b := binding("shared", "tool")
	b.RoleIDs = []string{"research"}
	b.Inputs = map[string]cfg.WorkflowInput{
		"text":    {Source: "argument"},
		"flag":    {Source: "argument"},
		"limit":   {Source: "argument", Required: true, Description: strings.Repeat("字", 512)},
		"details": {Source: "argument", Required: true},
	}
	d.Workflows.Tools = []cfg.WorkflowBinding{b}
	var saved cfg.Config
	harnessHTTP(t)("PUT", "/apps/"+s.AppID+"/harness/draft", d, http.StatusOK, &saved)
	if _, err := cfg.Publish(db, s, saved.Revision); err != nil {
		t.Fatal(err)
	}
	published, _, err := cfg.Published(db, s)
	if err != nil || len(published.Workflows.Tools) != 1 || published.Workflows.Tools[0].Inputs["limit"] != b.Inputs["limit"] {
		t.Fatalf("tool input policy lost: %v", err)
	}
	items, err := cfg.WorkflowCatalog(db, s)
	if err != nil || len(items) != 1 {
		t.Fatalf("workflow catalog: %v", err)
	}
	spec := items[0].Spec
	fields := cfg.WorkflowArguments(published.Workflows.Tools[0], spec)
	if len(fields) != 4 {
		t.Fatalf("unexpected fields %+v", fields)
	}
	for _, field := range fields {
		if !field.Required || field.HasDefault {
			t.Fatalf("required field lost: %+v", field)
		}
	}
	menu := binding("manual", "agent")
	menu.Inputs["limit"] = cfg.WorkflowInput{Source: "argument"}
	menu.Inputs["details"] = cfg.WorkflowInput{Source: "argument"}
	if args := cfg.WorkflowArguments(menu, spec); len(args) != 2 || args[0].Required || !args[0].HasDefault || args[1].Required {
		t.Fatalf("tool override changed manual fields %+v", args)
	}
}

func TestHarnessWorkflowRoleGrants(t *testing.T) {
	db, s, d := setupWorkflow(t)
	shared := binding("shared", "")
	// Removing a tool's last connection keeps the card but must revoke its
	// previous grant. Reusing that card in a shared tool keeps its inputs.
	path := "/apps/" + s.AppID + "/harness/draft"
	call := harnessHTTP(t)
	shared.Description = "查询资料时调用"
	shared.Inputs["category"] = cfg.WorkflowInput{Source: "argument", Description: "检索主题", Required: true}
	d.Layout["binding:shared"] = cfg.Position{X: 350, Y: 110}
	d.RootRole.Workflows.Tools = []cfg.WorkflowBinding{shared}
	menu := binding("open", "agent")
	menu.SourceBindingID = shared.ID
	d.Workflows.Manual = []cfg.WorkflowBinding{menu}
	var localOnly cfg.Config
	call("PUT", path, d, http.StatusOK, &localOnly)
	localOnly.Workflows.Manual[0].SourceBindingID = ""
	call("PUT", path, localOnly, http.StatusUnprocessableEntity, nil)
	localOnly.Workflows.Manual[0].SourceBindingID = shared.ID
	localOnly.RootRole.Workflows.Tools = nil
	localOnly.PendingWorkflows = []cfg.PendingWorkflow{{Workflows: []cfg.WorkflowBinding{shared}, Trigger: "on_demand", Description: shared.Description}}
	call("PUT", path, localOnly, http.StatusUnprocessableEntity, nil)
	localOnly.RootRole.Workflows.Tools = []cfg.WorkflowBinding{}
	var disconnected cfg.Config
	call("PUT", path, localOnly, http.StatusOK, &disconnected)
	if _, err := cfg.Debug(db, s, disconnected.Revision); !errors.Is(err, cfg.ErrUnconnected) {
		t.Fatalf("isolated tool still executable: %v", err)
	}
	if len(disconnected.PendingWorkflows) != 1 || disconnected.PendingWorkflows[0].Trigger != "on_demand" || len(disconnected.RootRole.Workflows.Tools) != 0 {
		t.Fatal("disconnected tool lost its trigger or retained its caller")
	}
	d = disconnected
	d.PendingWorkflows = []cfg.PendingWorkflow{}
	shared.RoleIDs = []string{"root", "research"}
	d.Workflows.Tools = []cfg.WorkflowBinding{shared}
	a, err := cfg.Save(db, s, d)
	if err != nil {
		t.Fatal(err)
	}
	if a.Workflows.Tools[0].Inputs["category"] != shared.Inputs["category"] || a.Layout["binding:shared"].X != 350 {
		t.Fatal("shared tool lost its arguments or position")
	}
	exec(t, db, "UPDATE core_app_releases SET version_id=902 WHERE app_id=801")
	a.RootRole.Workflows.Tools = []cfg.WorkflowBinding{binding("local", "")}
	b, err := cfg.Save(db, s, a)
	if err != nil || !slices.Equal(b.Workflows.Tools[0].RoleIDs, []string{"research"}) || len(a.Workflows.Tools[0].RoleIDs) != 2 {
		t.Fatalf("shared split: %v", err)
	}
	run := b
	if err := cfg.PinWorkflows(db, workspace, &run); err != nil {
		t.Fatal(err)
	}
	if len(run.Workflows.Tools) != 0 || len(run.RootRole.Workflows.Tools) != 1 || len(run.Roles[0].Workflows.Tools) != 1 || run.RootRole.Workflows.Tools[0].VersionID != "902" || run.Roles[0].Workflows.Tools[0].VersionID != "901" ||
		len(run.Workflows.Manual) != 1 || run.Workflows.Manual[0].SourceBindingID != shared.ID || run.Workflows.Manual[0].VersionID != "901" {
		t.Fatal("pinned roles must keep independently selected versions")
	}
	b.RootRole.Workflows.Tools = []cfg.WorkflowBinding{}
	c, err := cfg.Save(db, s, b)
	if err != nil || len(c.Workflows.Tools[0].RoleIDs) != 1 {
		t.Fatalf("independent removal restored a shared grant: %v", err)
	}
	c.Roles = nil
	c.Delegations = nil
	c.Layout = nil
	if _, err := cfg.Save(db, s, c); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("removed shared node left a dangling menu link: %v", err)
	}
	c.Workflows.Manual = []cfg.WorkflowBinding{}
	next, err := cfg.Save(db, s, c)
	if err != nil || len(next.Workflows.Tools) > 0 {
		t.Fatalf("deleted role left a reusable grant: %v", err)
	}

	other, err := app.CreateApp(workspace, owner, "Referenced", core_app.AppModeHarness, "", "")
	if err != nil {
		t.Fatal(err)
	}
	target := s
	target.AppID = other.ID
	ref, err := cfg.Get(db, target)
	if err != nil {
		t.Fatal(err)
	}
	ref.RootRole.ProviderID = "31"
	ref.RootRole.ModelID = "41"
	ref, err = cfg.Save(db, target, ref)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.Publish(db, target, ref.Revision); err != nil {
		t.Fatal(err)
	}
	next.Roles = []cfg.Role{{ID: "research", AppID: other.ID, Name: "Imported", FollowLatest: true}}
	next.Delegations = []cfg.Delegation{{From: "root", To: "research"}}
	next.Roles[0].Workflows.Pre = []cfg.WorkflowBinding{binding("local", "replace")}
	if _, err := cfg.Save(db, s, next); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("overrode imported role: %v", err)
	}
	next.Roles[0].Workflows = cfg.WorkflowSet{}
	next.Workflows.Tools = []cfg.WorkflowBinding{shared}
	if _, err := cfg.Save(db, s, next); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("granted imported role a tool: %v", err)
	}
	// A client that does not understand workflow stages must not silently
	// drop a required local step when switching to a published agent.
	imported := next.Roles[0]
	next.Workflows.Tools = []cfg.WorkflowBinding{}
	next.Roles[0] = cfg.Role{ID: imported.ID, Name: "Local", Workflows: cfg.WorkflowSet{
		Pre: []cfg.WorkflowBinding{binding("before-switch", "context")},
	}}
	local, err := cfg.Save(db, s, next)
	if err != nil {
		t.Fatal(err)
	}
	local.Roles[0] = imported
	if _, err := cfg.Save(db, s, local); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("switch cleared omitted local pre-step: %v", err)
	}
	local.Roles[0].Workflows.Pre = []cfg.WorkflowBinding{}
	switched, err := cfg.Save(db, s, local)
	if err != nil || switched.Roles[0].AppID != other.ID || len(switched.Roles[0].Workflows.Pre) != 0 {
		t.Fatalf("explicit clear and switch: %v", err)
	}
}

func TestHarnessWorkflowVersions(t *testing.T) {
	db, s, d := setupWorkflow(t)
	floating := binding("latest", "context")
	floating.FollowLatest = true
	d.Workflows.Pre = []cfg.WorkflowBinding{binding("fixed", "context"), floating}
	saved, err := cfg.Save(db, s, d)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Workflows.Pre[1].VersionID != "" {
		t.Fatal("follow latest was pinned in draft")
	}
	exec(t, db, "UPDATE core_app_releases SET version_id=902 WHERE app_id=801")
	run := saved
	if err := cfg.PinWorkflows(db, workspace, &run); err != nil {
		t.Fatal(err)
	}
	if run.Workflows.Pre[0].VersionID != "901" || run.Workflows.Pre[1].VersionID != "902" || !run.Workflows.Pre[1].FollowLatest {
		t.Fatal("incorrect version strategy")
	}
	changed := strings.Replace(workflowSnapshot, `"name":"flag"`, `"name":"new_required"`, 1)
	exec(t, db, "INSERT INTO core_app_versions(id,workspace_id,app_id,mode,snapshot) VALUES (904,?,801,'workflow',?)", workspace, changed)
	exec(t, db, "UPDATE core_app_releases SET version_id=904 WHERE app_id=801")
	if _, err := cfg.Publish(db, s, saved.Revision); !errors.Is(err, cfg.ErrInvalid) || !strings.Contains(err.Error(), "new_required") {
		t.Fatalf("missing updated field: %v", err)
	}
	if err := cfg.PinWorkflows(db, workspace, &saved); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("incompatible version selected: %v", err)
	}
	if saved.Workflows.Pre[1].VersionID != "" || run.Workflows.Pre[1].VersionID != "902" {
		t.Fatal("invalid pin mutated another copy")
	}
	exec(t, db, "UPDATE core_app_releases SET enabled=false WHERE app_id=801")
	saved.Workflows.Pre = saved.Workflows.Pre[:1]
	if err := cfg.PinWorkflows(db, workspace, &saved); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("disabled pinned app: %v", err)
	}
}

func TestHarnessWorkflowCatalogHTTP(t *testing.T) {
	db, s, d := setupWorkflow(t)
	// This test verifies submission and deduplication without a worker.
	d.Stream = true
	pre := binding("private-pre", "reference")
	menu := binding("user-analysis", "direct")
	menu.SourceBindingID = pre.ID
	menu.ReuseFrom = pre.ID
	menu.Description = "User-facing description"
	menu.AllowSwitch = true
	menu.Inputs["flag"] = cfg.WorkflowInput{Source: "argument"}
	menu.Inputs["text"] = cfg.WorkflowInput{Source: "argument"}
	menu.Inputs["category"] = cfg.WorkflowInput{Source: "constant", Value: "private-constant"}
	d.Workflows.Pre = []cfg.WorkflowBinding{pre}
	d.Workflows.Manual = []cfg.WorkflowBinding{menu}
	d.RootRole.Workflows.Tools = []cfg.WorkflowBinding{binding("private-root-tool", "")}
	saved, err := cfg.Save(db, s, d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cfg.Publish(db, s, saved.Revision); err != nil {
		t.Fatal(err)
	}
	saved.Workflows.Manual[0].SourceBindingID = "private-root-tool"
	if _, err := cfg.Save(db, s, saved); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("reused an existing menu ID on a different node: %v", err)
	}
	saved.Workflows.Manual[0].SourceBindingID = pre.ID
	saved.Workflows.Manual[0].Name = "private-unpublished"
	if _, err := cfg.Save(db, s, saved); err != nil {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE core_app_releases SET version_id=902 WHERE app_id=801")

	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("current_user_id", c.GetHeader("Test-User")) })
	r.GET("/v1/workspace/:workspace_id/apps/:app_id/harness/workflows", agent.WorkflowCatalog)
	r.GET("/v1/plaza/workspace/:workspace_id/apps/:app_id/workflows", agent.ManualWorkflows)
	r.POST("/v1/plaza/workspace/:workspace_id/apps/:app_id/runs", agent.Submit(harness.OriginPlaza))
	call := func(who, path, body string, code int, dst any) string {
		t.Helper()
		method := http.MethodGet
		if body != "" {
			method = http.MethodPost
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Test-User", who)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s: got %d %s", path, w.Code, w.Body.String())
		}
		if dst != nil {
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("catalog may be cached across users")
			}
			res := struct {
				Data struct {
					Items any `json:"items"`
				} `json:"data"`
			}{}
			res.Data.Items = dst
			if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
				t.Fatal(err)
			}
		}
		return w.Body.String()
	}
	catalog := "/v1/workspace/" + workspace + "/apps/" + s.AppID + "/harness/workflows"
	plaza := "/v1/plaza/workspace/" + workspace + "/apps/" + s.AppID
	var list []cfg.WorkflowItem
	payload := call("21", catalog, "", 200, &list)
	if len(list) != 2 || !list[0].Current || list[0].VersionID != "902" || list[1].Current || list[1].VersionID != "901" || strings.Contains(payload, "private-") {
		t.Fatalf("bad owner catalog: %s", payload)
	}
	call("22", catalog, "", 404, nil)
	call("23", catalog, "", 404, nil)
	call("23", plaza+"/workflows", "", 404, nil)
	var visible []cfg.ManualWorkflow
	payload = call("22", plaza+"/workflows", "", 200, &visible)
	if len(visible) != 1 || visible[0].BindingID != menu.ID || !visible[0].AllowSwitch || visible[0].Mode != "direct" ||
		len(visible[0].Inputs) != 2 || visible[0].Inputs[0].Name != "text" || visible[0].Inputs[1].Name != "flag" ||
		strings.Contains(payload, "private-") || strings.Contains(payload, "app_id") || strings.Contains(payload, "version_id") || strings.Contains(payload, "source_binding_id") {
		t.Fatalf("bad projected menu: %s", payload)
	}
	call("22", plaza+"/runs", `{"request_id":"invalid-field","query":"test","workflow":{"binding_id":"user-analysis","app_id":"801"}}`, 422, nil)
	call("22", plaza+"/runs", `{"request_id":"invalid-source","query":"test","workflow":{"binding_id":"user-analysis","source_binding_id":"private-pre"}}`, 422, nil)
	call("22", plaza+"/runs", `{"request_id":"guess-source","query":"test","workflow":{"binding_id":"private-pre"}}`, 404, nil)
	call("22", plaza+"/runs", `{"request_id":"guess-hidden","query":"test","workflow":{"binding_id":"private-root-tool"}}`, 404, nil)
	call("22", plaza+"/runs", `{"request_id":"wrong-type","query":"test","workflow":{"binding_id":"user-analysis","inputs":{"flag":"false","text":"sample"}}}`, 422, nil)
	request := `{"request_id":"submit-once","query":"test","workflow":{"binding_id":"user-analysis","inputs":{"flag":false,"text":"sample"}}}`
	call("22", plaza+"/runs", request, 200, nil)
	call("22", plaza+"/runs", request, 200, nil)
	call("22", plaza+"/runs", strings.Replace(request, "false", "true", 1), 409, nil)
	var count int64
	if err := db.Table("harness_runs").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("expected one run, got %d: %v", count, err)
	}
	exec(t, db, "UPDATE core_app_releases SET enabled=false WHERE app_id=801")
	call("21", catalog, "", 200, &list)
	if len(list) != 0 {
		t.Fatal("disabled app present in catalog")
	}
}
