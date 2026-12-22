package apikey_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	model "github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/app/services/apikey"
)

func TestAPIKeyAppScopes(t *testing.T) {
	db := setup(t)
	rows := map[string][]string{"30": {apikey.ScopeRun}, "31": {apikey.ScopeRead, apikey.ScopeRunsRead}}
	for i, in := range []apikey.Input{
		{AppScopes: map[string][]string{}},
		{AppScopes: map[string][]string{"30": {}}},
		{AppScopes: map[string][]string{"30": {apikey.ScopeRun}, "31": nil}},
		{AppScopes: map[string][]string{"30": {"*"}}},
		{AppScopes: map[string][]string{"30": {apikey.ScopeRead, apikey.ScopeRead}}},
		{AppScopes: map[string][]string{"030": {apikey.ScopeRead}}},
		{AppScopes: map[string][]string{"30": {apikey.ScopeRead}, "32": {apikey.ScopeRun}}},
		{AppScopes: map[string][]string{"33": {apikey.ScopeRun}}},
		{AppScopes: map[string][]string{"34": {apikey.ScopeRead}}},
		{AppScopes: rows, AllApps: true},
		{AppScopes: rows, AppIDs: []string{"30"}},
		{AppScopes: rows, Scopes: []string{apikey.ScopeRun}},
		{AppScopes: rows, Scopes: []string{apikey.ScopeRead}, AllApps: true},
		{AppScopes: map[string][]string{}, Scopes: []string{apikey.ScopeRead}, AppIDs: []string{"30"}},
	} {
		in.Name = "invalid"
		if _, token, err := apikey.Create(db, "10", "20", in); !errors.Is(err, apikey.ErrInvalid) || token != "" {
			t.Fatalf("invalid app scope case %d: %v", i, err)
		}
	}
	in := apikey.Input{Name: "by app", AppScopes: rows}
	view, token, err := apikey.Create(db, "10", "20", in)
	if err != nil || view.AllApps || !reflect.DeepEqual(view.AppScopes, rows) || view.AppIDs == nil || view.Scopes == nil ||
		len(view.AppIDs) != 0 || len(view.Scopes) != 0 {
		t.Fatal("incorrect per-app key", err)
	}
	if p, err := apikey.Authenticate(db, token, apikey.ScopeRead, ""); err != nil || p.AllApps || !slices.Equal(p.AppIDs, []string{"31"}) {
		t.Fatal("catalog exposed a run-only app", err)
	}
	for _, test := range []struct {
		scope, app string
		allowed    bool
	}{
		{apikey.ScopeRun, "30", true},
		{apikey.ScopeRun, "31", false},
		{apikey.ScopeRunsRead, "30", false},
		{apikey.ScopeRunsRead, "31", true},
		{apikey.ScopeRun, "32", false},
	} {
		p, err := apikey.Authenticate(db, token, test.scope, test.app)
		if test.allowed {
			if err != nil || p.AllApps || !slices.Equal(p.AppIDs, []string{test.app}) {
				t.Fatal("missing app grant", test.scope, test.app, err)
			}
		} else if !errors.Is(err, apikey.ErrDenied) {
			t.Fatal("scope crossed app boundary", test.scope, test.app, err)
		}
	}
	if _, err := apikey.AuthorizeRun(db, view.ID, "10", "30"); err != nil {
		t.Fatal("worker rejected allowed app", err)
	}
	if _, err := apikey.AuthorizeRun(db, view.ID, "10", "31"); !errors.Is(err, apikey.ErrDenied) {
		t.Fatal("worker accepted a read-only app", err)
	}
	exec(t, db, "UPDATE core_app_releases SET enabled=false WHERE app_id=30")
	if _, err := apikey.AuthorizeRun(db, view.ID, "10", "30"); !errors.Is(err, apikey.ErrDenied) {
		t.Fatal("worker retained an unpublished grant", err)
	}
	in.Revision, in.Enabled = view.Revision, new(false)
	changed := in
	changed.AppScopes = map[string][]string{"30": {apikey.ScopeRunsRead}, "31": rows["31"]}
	if _, err := apikey.Update(db, "10", "21", view.ID, changed); !errors.Is(err, apikey.ErrInvalid) {
		t.Fatal("disable bypassed validation of changed permissions on an unavailable app", err)
	}
	disabled, err := apikey.Update(db, "10", "21", view.ID, in)
	if err != nil || disabled.Enabled || !reflect.DeepEqual(disabled.AppScopes, rows) {
		t.Fatal("unpublished app prevented disabling unchanged key", err)
	}
	in.Revision, in.Enabled = disabled.Revision, new(true)
	if _, err := apikey.Update(db, "10", "21", view.ID, in); !errors.Is(err, apikey.ErrInvalid) {
		t.Fatal("re-enabled unavailable grant", err)
	}
	in.AppScopes, in.AppIDs, in.Scopes = nil, []string{"31"}, []string{apikey.ScopeRun}
	if updated, err := apikey.Update(db, "10", "21", view.ID, in); err != nil || updated.AppScopes != nil {
		t.Fatal("failed to switch back to a shared allowlist", err)
	}
	if _, err := apikey.Authenticate(db, token, apikey.ScopeRunsRead, "31"); !errors.Is(err, apikey.ErrDenied) {
		t.Fatal("old per-app grant survived update", err)
	}
	if _, err := apikey.AuthorizeRun(db, view.ID, "10", "31"); err != nil {
		t.Fatal("worker did not see new shared grant", err)
	}
	// Invalid persisted row permissions cannot fall back to the valid
	// allowlist. The switch to a shared grant must have cleared the column.
	update := db.Exec("UPDATE api_keys SET app_scopes='{}' WHERE id=? AND app_scopes IS NULL", view.ID)
	if update.Error != nil || update.RowsAffected != 1 {
		t.Fatal("switching modes left the previous app permissions in storage", update.Error)
	}
	if _, err := apikey.AuthorizeRun(db, view.ID, "10", "31"); !errors.Is(err, apikey.ErrDenied) {
		t.Fatal("empty app permission map inherited shared permissions", err)
	}
}

func TestAPIKeyApprovalScope(t *testing.T) {
	db := setup(t)
	input := apikey.Input{Name: "existing", AllApps: true, Scopes: []string{apikey.ScopeRead, apikey.ScopeRun, apikey.ScopeRunsRead}}
	v, token, err := apikey.Create(db, "10", "20", input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := apikey.Authenticate(db, token, "runs:approve", "31"); !errors.Is(err, apikey.ErrDenied) {
		t.Fatal("existing permissions granted approval", err)
	}
	input.Enabled, input.Revision = new(true), v.Revision
	input.Scopes = append(input.Scopes, apikey.ScopeRunsApprove)
	shared, err := apikey.Update(db, "10", "20", v.ID, input)
	if err != nil {
		t.Fatal("failed to explicitly grant approval", err)
	}
	if _, err := apikey.Authenticate(db, token, "runs:approve", "30"); !errors.Is(err, apikey.ErrDenied) {
		t.Fatal("workflow accepted an approval scope", err)
	}
	if p, err := apikey.Authenticate(db, token, "runs:approve", "31"); err != nil || p.KeyID != v.ID || p.UserID != "20" || p.AppMode != "harness" {
		t.Fatal("missing Harness approval grant", err)
	}
	exec(t, db, "INSERT INTO core_apps(id,workspace_id,name,mode) VALUES (37,10,'Other agent','harness')")
	exec(t, db, "INSERT INTO core_app_versions(id,workspace_id,app_id,mode,snapshot,draft_revision) VALUES (51,10,37,'harness','{}',1)")
	exec(t, db, "INSERT INTO core_app_releases(id,workspace_id,app_id,mode,enabled,version_id) VALUES (47,10,37,'harness',true,51)")
	input.Revision, input.AllApps, input.Scopes = shared.Revision, false, nil
	input.AppScopes = map[string][]string{"37": {apikey.ScopeRun}, "31": {apikey.ScopeRunsApprove}}
	scoped, err := apikey.Update(db, "10", "20", v.ID, input)
	if err != nil {
		t.Fatal("failed to set per-agent approval", err)
	}
	if _, err := apikey.AuthorizeRun(db, v.ID, "10", "31"); !errors.Is(err, apikey.ErrDenied) {
		t.Fatal("approval granted run permission", err)
	}
	if _, err := apikey.AuthorizeApproval(db, v.ID, "10", "37"); !errors.Is(err, apikey.ErrDenied) {
		t.Fatal("approval crossed agent", err)
	}
	if _, err := apikey.AuthorizeApproval(db, v.ID, "10", "31"); !errors.Is(err, apikey.ErrDenied) {
		t.Fatal("approval borrowed another agent's run grant", err)
	}
	input.Revision = scoped.Revision
	input.AppScopes["31"] = []string{apikey.ScopeRun, apikey.ScopeRunsApprove}
	scoped, err = apikey.Update(db, "10", "20", v.ID, input)
	if err != nil {
		t.Fatal("failed to grant both scopes on the same agent", err)
	}
	if p, err := apikey.AuthorizeApproval(db, v.ID, "10", "31"); err != nil || p.UserID != "20" || p.WorkspaceID != "10" || !slices.Equal(p.AppIDs, []string{"31"}) {
		t.Fatal("approval recheck lost key binding", err)
	}
	if _, err := apikey.AuthorizeApproval(db, v.ID, "11", "31"); !errors.Is(err, apikey.ErrDenied) {
		t.Fatal("approval crossed workspace", err)
	}
	if db.Dialector.Name() == "postgres" {
		tx := db.Begin()
		_, checkErr := apikey.AuthorizeApproval(tx, v.ID, "10", "31")
		// Concurrent edits and revocations must wait for the approval decision.
		locked := db.Exec("SELECT id FROM api_keys WHERE id=? FOR UPDATE NOWAIT", v.ID).Error
		tx.Rollback()
		var state interface{ SQLState() string }
		if checkErr != nil || !errors.As(locked, &state) || state.SQLState() != "55P03" {
			t.Fatal("approval failed to hold the key row", checkErr, locked)
		}
	}
	input.Revision = scoped.Revision
	input.AppScopes["31"] = []string{apikey.ScopeRun}
	if _, err = apikey.Update(db, "10", "20", v.ID, input); err != nil {
		t.Fatal("failed to revoke approval", err)
	}
	if _, err := apikey.Authenticate(db, token, "runs:approve", "31"); !errors.Is(err, apikey.ErrDenied) {
		t.Fatal("retained approval after removal", err)
	}
	if _, err := apikey.AuthorizeApproval(db, v.ID, "10", "31"); !errors.Is(err, apikey.ErrDenied) {
		t.Fatal("approval recheck retained a removed grant", err)
	}
}

func TestAPIKeyAppScopesUpgrade(t *testing.T) {
	const name = "2026_12_21_000003_add_api_key_app_scopes"
	db := setup(t)
	_, restricted := issue(t, db)
	_, all, err := apikey.Create(db, "10", "20", apikey.Input{Name: "all", AllApps: true, Scopes: []string{apikey.ScopeRun}})
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, "ALTER TABLE api_keys DROP COLUMN app_scopes")
	var before, after []model.Key
	if err := db.Order("id").Find(&before).Error; err != nil || len(before) != 2 {
		t.Fatal("missing legacy keys", err)
	}
	replayKeyMigration(t, db, name)
	if err := db.Where("app_scopes IS NULL").Order("id").Find(&after).Error; err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("migration rewrote existing permissions or credentials", err)
	}
	if _, err := apikey.Authenticate(db, restricted, apikey.ScopeRun, "31"); !errors.Is(err, apikey.ErrDenied) {
		t.Fatal("legacy allowlist expanded", err)
	}
	if _, err := apikey.Authenticate(db, all, apikey.ScopeRun, "31"); err != nil {
		t.Fatal("legacy all-apps grant lost", err)
	}
	rows := map[string][]string{"30": {apikey.ScopeRun}, "31": {apikey.ScopeRead}}
	v, _, err := apikey.Create(db, "10", "20", apikey.Input{Name: "rows", AppScopes: rows})
	if err != nil {
		t.Fatal(err)
	}
	replayKeyMigration(t, db, name)
	var saved model.Key
	if err := db.Where("id=?", v.ID).Take(&saved).Error; err != nil || !reflect.DeepEqual(saved.AppScopes, rows) {
		t.Fatal("migration replay erased per-app grants", err)
	}
}
