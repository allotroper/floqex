package routes_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/services/external"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestExternalAllApps(t *testing.T) {
	testWorkflowDatabases(t, testExternalAllApps)
}

func testExternalAllApps(t *testing.T, dialect gorm.Dialector) {
	t.Helper()
	router, db, owner, member := externalRouterDB(t, dialect)
	call := externalCalls(t, router)
	// Start with one live release in another workspace and none here.
	for _, q := range []string{
		"UPDATE core_apps SET workspace_id=1900000000000000002 WHERE id=31",
		"UPDATE core_app_releases SET workspace_id=1900000000000000002 WHERE app_id=31",
		"UPDATE core_app_releases SET enabled=false WHERE app_id=30",
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	in := gin.H{"name": "all", "scopes": []string{"agents:read", "agents:run", "runs:read"}}
	call("POST", keyPath, owner, in, 422)
	in["all_apps"], in["app_ids"] = false, []string{}
	call("POST", keyPath, owner, in, 422)
	in["all_apps"] = true
	call("POST", keyPath, member, in, 403)
	delete(in, "app_ids")
	created := call("POST", keyPath, owner, in, 201)
	token := created["secret"].(string)
	key := created["key"].(map[string]any)
	item := keyPath + "/" + key["id"].(string)
	checkAll := func(row map[string]any) {
		t.Helper()
		ids, ok := row["app_ids"].([]any)
		if row["all_apps"] != true || !ok || len(ids) != 0 {
			t.Fatal("expected all_apps=true and an empty JSON array")
		}
	}
	checkApps := func(want ...string) {
		t.Helper()
		var ids []string
		for _, raw := range call("GET", agentsPath, token, nil, 200)["agents"].([]any) {
			ids = append(ids, raw.(map[string]any)["id"].(string))
		}
		slices.Sort(ids)
		if !slices.Equal(ids, want) {
			t.Fatalf("apps=%v, want %v", ids, want)
		}
	}
	checkAll(key)
	checkApps()
	const later = agentsPath + "/32/runs"
	query := gin.H{"query": "hello"}
	for _, path := range []string{workflowPath, agentsPath + "/31/runs", later} {
		call("POST", path, token, query, 403)
	}
	if err := db.Exec("UPDATE core_app_releases SET enabled=true WHERE app_id=30").Error; err != nil {
		t.Fatal(err)
	}
	_, publish := workflowRelease(t, "32")
	publish(strings.Replace(echoRelease, `"slug":"start"`, `"slug":"start","async":true`, 1))
	checkApps("30", "32")
	checkAll(call("GET", keyPath, owner, nil, 200)["keys"].([]any)[0].(map[string]any))
	if got := call("POST", workflowPath, token, query, 200); got["answer"] != "已发布 hello" {
		t.Fatal("missing answer from re-enabled release")
	}
	enqueue := func() string {
		t.Helper()
		return later + "/" + call("POST", later, token, query, 202)["run_id"].(string)
	}
	process := func() {
		t.Helper()
		if worked, err := external.ProcessWorkflow(t.Context(), db); err != nil || !worked {
			t.Fatal("worker failed to claim queued workflow", err)
		}
	}
	done := enqueue()
	process()
	if got := call("GET", done, token, nil, 200); got["status"] != "succeeded" || got["answer"] != "已发布 hello" {
		t.Fatal("worker could not execute a newly published app")
	}

	pending := enqueue()
	in["enabled"], in["revision"], in["app_ids"] = true, 1, []string{"30"}
	call("PUT", item, owner, in, 422) // all_apps conflicts with a nonempty list.
	delete(in, "all_apps")            // An older client supplies only the allowlist.
	limited := call("PUT", item, owner, in, 200)
	if limited["all_apps"] != false || !slices.Equal(limited["app_ids"].([]any), []any{"30"}) {
		t.Fatal("missing explicit allowlist after narrowing access")
	}
	checkApps("30")
	call("POST", later, token, query, 403)
	call("GET", done, token, nil, 403)
	process()
	in["all_apps"], in["app_ids"], in["revision"] = true, []string{}, 2
	checkAll(call("PUT", item, owner, in, 200))
	checkApps("30", "32")
	if got := call("GET", pending, token, nil, 200); got["status"] != "failed" || got["error_code"] != "authorization_revoked" || got["answer"] != nil {
		t.Fatal("worker ignored the narrower app grant")
	}
	if err := db.Exec("UPDATE core_app_releases SET enabled=false WHERE app_id=32").Error; err != nil {
		t.Fatal(err)
	}
	checkApps("30")
	call("GET", done, token, nil, 403)
	call("POST", later, token, query, 403)
	in["revision"], in["enabled"] = 3, false
	checkAll(call("PUT", item, owner, in, 200))
	call("GET", agentsPath, token, nil, 401)
	call("POST", workflowPath, token, query, 401)
}
