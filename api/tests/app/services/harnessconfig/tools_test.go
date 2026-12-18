package harnessconfig_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"testing"

	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/services/app"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"gorm.io/gorm"
)

const (
	draftSQL   = "SELECT config FROM harness_drafts WHERE app_id=?"
	versionSQL = "SELECT snapshot FROM core_app_versions WHERE id=?"
)

func storedJSON(t *testing.T, db *gorm.DB, query, id string) string {
	t.Helper()
	var text string
	if err := db.Raw(query, id).Row().Scan(&text); err != nil {
		t.Fatal(err)
	}
	return text
}

func assertStoredConfig(t *testing.T, raw string, want cfg.Config) {
	t.Helper()
	var got cfg.Config
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatal("stored configuration differs from the API result")
	}
}

func assertNoTools(t *testing.T, c cfg.Config) {
	t.Helper()
	for _, r := range append([]cfg.Role{c.RootRole}, c.Roles...) {
		if r.Tools == nil || len(r.Tools) != 0 {
			t.Errorf("%s.tools must be an empty array, got %#v", r.ID, r.Tools)
		}
	}
}

func TestHarnessRejectToolWrites(t *testing.T) {
	for _, tc := range []struct{ target, tool string }{
		{"root", "quote"}, {"child", "quote"}, {"child", "unknown"},
	} {
		t.Run(tc.target+"_"+tc.tool, func(t *testing.T) {
			db, s, _ := setup(t)
			call := harnessHTTP(t)
			path := "/apps/" + s.AppID + "/harness/draft"
			team, ok := cfg.NewTemplate("meeting_notes")
			if !ok || len(team.Roles) != 2 {
				t.Fatal("missing meeting template roles")
			}
			var c cfg.Config
			call("PUT", path, team, http.StatusOK, &c)
			before := storedJSON(t, db, draftSQL, s.AppID)
			// A valid edit to the first child must not be partially applied.
			c.Roles[0].Prompt = "新的会议记录要求"
			if tc.target == "root" {
				c.RootRole.Tools = []string{tc.tool}
			} else {
				c.Roles[1].Tools = []string{tc.tool}
			}
			call("PUT", path, c, http.StatusUnprocessableEntity, nil)
			if storedJSON(t, db, draftSQL, s.AppID) != before {
				t.Fatal("rejected tool assignment changed the draft")
			}
			c.RootRole.Tools, c.Roles[1].Tools = []string{}, []string{}
			call("PUT", path, c, http.StatusOK, nil)
			c.Revision++
			assertStoredConfig(t, storedJSON(t, db, draftSQL, s.AppID), c)
		})
	}
	// Exercise creation validation without a conflicting draft row.
	db, s, blank := setup(t)
	s.AppID = "101"
	exec(t, db, "INSERT INTO core_apps(id,workspace_id,user_id,name,mode) VALUES(101,?,?,'new','harness')", workspace, owner.ID)
	blank.RootRole.Tools = []string{"quote"}
	if err := cfg.Initialize(db, s, blank); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("initial draft accepted a tool: %v", err)
	}
}

func TestHarnessLegacyTools(t *testing.T) {
	db, s, blank := setup(t)
	call := harnessHTTP(t)
	path := "/apps/" + s.AppID + "/harness/draft"
	// Simulate rows written before tool removal, without using the new write API.
	legacy := configured(blank)
	legacy.RootRole.Tools = []string{"quote"}
	legacy.Roles[0].Tools = []string{"quote"}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE harness_drafts SET config=? WHERE app_id=?", string(raw), s.AppID)
	var draft cfg.Config
	call("GET", path, nil, http.StatusOK, &draft)
	assertNoTools(t, draft)
	if draft.Revision != 1 || draft.RootRole.Prompt != legacy.RootRole.Prompt || len(draft.Roles) != 1 {
		t.Fatal("legacy draft lost content or revision")
	}
	debug, err := cfg.Debug(db, s, draft.Revision)
	if err != nil || len(debug.Roles) != 1 || debug.Roles[0].ModelID != "41" {
		t.Fatalf("debug failed to resolve the legacy draft: %v", err)
	}
	assertNoTools(t, debug)
	first, err := cfg.Publish(db, s, draft.Revision)
	if err != nil {
		t.Fatal(err)
	}
	assertStoredConfig(t, storedJSON(t, db, versionSQL, first.VersionID), debug)
	exec(t, db, "UPDATE core_app_versions SET snapshot=? WHERE id=?", string(raw), first.VersionID)
	live, id, err := cfg.Published(db, s)
	if err != nil || id != first.VersionID || len(live.Roles) != 1 {
		t.Fatalf("could not read legacy snapshot: %v", err)
	}
	assertNoTools(t, live)
	if storedJSON(t, db, draftSQL, s.AppID) != string(raw) || storedJSON(t, db, versionSQL, id) != string(raw) {
		t.Fatal("reading, debugging or publishing rewrote legacy data")
	}

	draft.RootRole.Prompt = "编辑后的指令"
	var edited cfg.Config
	call("PUT", path, draft, http.StatusOK, &edited)
	assertNoTools(t, edited)
	assertStoredConfig(t, storedJSON(t, db, draftSQL, s.AppID), edited)
	second, err := cfg.Publish(db, s, edited.Revision)
	if err != nil || edited.Revision != 2 || second.VersionID == first.VersionID {
		t.Fatalf("could not republish edited draft: %v", err)
	}
	caller, err := app.CreateApp(workspace, owner, "caller", core_app.AppModeHarness, "", "")
	if err != nil {
		t.Fatal(err)
	}
	parent := s
	parent.AppID = caller.ID
	pinned, id, err := cfg.Resolve(db, parent, cfg.Role{AppID: s.AppID, VersionID: first.VersionID})
	if err != nil || id != first.VersionID || pinned.RootRole.Prompt != legacy.RootRole.Prompt || storedJSON(t, db, versionSQL, id) != string(raw) {
		t.Fatalf("fixed reference to the old release changed: %v", err)
	}
	assertNoTools(t, pinned)
}
