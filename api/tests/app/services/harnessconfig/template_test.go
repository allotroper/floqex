package harnessconfig_test

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/allotroper/floqex/api/app/models/core_app"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/gin-gonic/gin"
)

func TestCreateHarnessTemplate(t *testing.T) {
	db, _, blank := setup(t)
	for _, tc := range []struct {
		template string
		children []string
	}{
		{"omitted", nil},
		{"empty", nil},
		{"meeting_notes", []string{"recorder", "planner"}},
		{"proposal_review", []string{"reviewer", "risk"}},
		{"copywriting", []string{"writer", "editor"}},
	} {
		t.Run(tc.template, func(t *testing.T) {
			call := harnessHTTP(t)
			body := gin.H{"name": "测试助手", "mode": "harness"}
			switch tc.template {
			case "omitted":
			case "empty":
				body["harness_template"] = ""
			default:
				body["harness_template"] = tc.template
			}
			var app core_app.CoreApp
			call("POST", "/apps", body, http.StatusCreated, &app)
			if app.ID == "" || app.WorkspaceId != workspace || app.Mode != "harness" || app.WorkflowId != nil || app.Name != body["name"] {
				t.Fatal("expected a Harness app in the requested workspace without a workflow")
			}
			path := "/apps/" + app.ID + "/harness/draft"
			var draft cfg.Config
			call("GET", path, nil, http.StatusOK, &draft)
			if draft.IncludeSteps == nil || *draft.IncludeSteps {
				t.Fatal("new Harness apps must explicitly default to final answers only")
			}
			if draft.Revision != 1 || draft.RootRole.ID != "root" || len(draft.Roles) != len(tc.children) || len(draft.Delegations) != len(tc.children) {
				t.Fatalf("unexpected initial draft: revision %d, %d roles, edges %v", draft.Revision, len(draft.Roles), draft.Delegations)
			}
			assertNoTools(t, draft)
			assertStoredConfig(t, storedJSON(t, db, draftSQL, app.ID), draft)
			if len(tc.children) == 0 {
				if !reflect.DeepEqual(draft, blank) || draft.RootRole.Prompt != "" {
					t.Fatal("blank Harness draft changed")
				}
				return
			}
			for _, id := range tc.children {
				if !slices.ContainsFunc(draft.Roles, func(r cfg.Role) bool { return r.ID == id }) ||
					!slices.ContainsFunc(draft.Delegations, func(e cfg.Delegation) bool {
						return e.From == "root" && e.To == id && len(e.Workflows) == 0
					}) {
					t.Fatalf("missing role or root delegation to %q", id)
				}
			}
			for _, role := range append([]cfg.Role{draft.RootRole}, draft.Roles...) {
				if strings.TrimSpace(role.Name) == "" || !strings.ContainsFunc(role.Prompt, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
					t.Fatalf("%s needs a name and Chinese instructions", role.ID)
				}
				if role.AllowTemporary || role.AppID != "" || role.VersionID != "" || role.FollowLatest || role.ProviderID != "" || role.ModelID != "" {
					t.Fatalf("%s grants delegation or binds resources without user configuration", role.ID)
				}
				if tc.template == "meeting_notes" && (role.ID == "recorder" && role.Name != "记录员" ||
					role.ID == "planner" && role.Name != "行动项整理员") {
					t.Fatalf("unexpected meeting role %s: %s", role.ID, role.Name)
				}
			}
			draft.RootRole.ProviderID, draft.RootRole.ModelID = "31", "41"
			draft.Roles[0].Prompt = "用户修改后的指令"
			var updated, saved cfg.Config
			call("PUT", path, draft, http.StatusOK, &updated)
			call("GET", path, nil, http.StatusOK, &saved)
			draft.Revision++
			if !reflect.DeepEqual(updated, draft) || !reflect.DeepEqual(saved, draft) {
				t.Fatal("edited template did not round-trip as a regular draft")
			}
		})
	}
}

func TestInvalidHarnessTemplate(t *testing.T) {
	db, _, _ := setup(t)
	for _, tc := range []struct{ name, mode, harnessTemplate, workflowTemplate string }{
		{"unknown", "harness", "unknown", ""},
		{"retired_quote_check", "harness", "quote_check", ""},
		{"workflow_template_name", "harness", "summary", ""},
		{"workflow_template_field", "harness", "", "summary"},
		{"misplaced_harness", "harness", "", "meeting_notes"},
		{"misplaced_workflow", "workflow", "summary", ""},
		{"mixed_harness", "harness", "meeting_notes", "summary"},
		{"workflow_mode", "workflow", "meeting_notes", ""},
		{"mixed_workflow", "workflow", "meeting_notes", "summary"},
		{"normal_mode", "normal", "copywriting", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			harnessHTTP(t)("POST", "/apps", gin.H{
				"name": "不应创建", "mode": tc.mode,
				"harness_template": tc.harnessTemplate, "workflow_template": tc.workflowTemplate,
			}, http.StatusUnprocessableEntity, nil)
		})
	}
	// setup creates one existing Harness app and its blank draft.
	for table, want := range map[string]int64{"core_apps": 1, "harness_drafts": 1, "core_app_workflows": 0} {
		var count int64
		if err := db.Table(table).Count(&count).Error; err != nil || count != want {
			t.Errorf("%s: got %d rows, want %d: %v", table, count, want, err)
		}
	}
}
