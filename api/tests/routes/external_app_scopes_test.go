package routes_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/services/external"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestExternalAppScopes(t *testing.T) {
	testWorkflowDatabases(t, testExternalAppScopes)
}

func testExternalAppScopes(t *testing.T, dialect gorm.Dialector) {
	t.Helper()
	router, db, owner, member := externalRouterDB(t, dialect)
	call := externalCalls(t, router)
	_, publish := workflowRelease(t, "31")
	publish(strings.Replace(echoRelease, `"slug":"start"`, `"slug":"start","async":true`, 1))
	const second = agentsPath + "/31/runs"
	rows := map[string][]string{"30": {"agents:read", "runs:read"}, "31": {"agents:run"}}
	in := gin.H{"name": "application permissions", "app_scopes": rows}
	call("POST", keyPath, member, in, 403)
	call("POST", keyPath, owner, gin.H{"name": "empty", "app_scopes": gin.H{}, "all_apps": true, "scopes": []string{"agents:read"}}, 422)
	created := call("POST", keyPath, owner, in, 201)
	token := created["secret"].(string)
	row := created["key"].(map[string]any)
	item := keyPath + "/" + row["id"].(string)
	checkGrant := func(grant map[string]any) {
		t.Helper()
		scopes, ok := grant["scopes"].([]any)
		ids, okIDs := grant["app_ids"].([]any)
		got, _ := json.Marshal(grant["app_scopes"])
		want, _ := json.Marshal(in["app_scopes"])
		if !ok || !okIDs || len(scopes) != 0 || len(ids) != 0 || grant["all_apps"] != false || string(got) != string(want) {
			t.Fatal("per-app response merged permissions or omitted empty arrays")
		}
	}
	checkGrant(row)
	checkGrant(call("GET", keyPath, owner, nil, 200)["keys"].([]any)[0].(map[string]any))
	agents := call("GET", agentsPath, token, nil, 200)["agents"].([]any)
	if len(agents) != 1 || agents[0].(map[string]any)["id"] != "30" {
		t.Fatal("catalog included a run-only app")
	}
	query := gin.H{"query": "test"}
	call("POST", workflowPath, token, query, 403)
	submit := func() string {
		t.Helper()
		return second + "/" + call("POST", second, token, query, 202)["run_id"].(string)
	}
	process := func() {
		t.Helper()
		if worked, err := external.ProcessWorkflow(t.Context(), db); err != nil || !worked {
			t.Fatal("worker failed to claim a submitted workflow", err)
		}
	}
	done := submit()
	process()
	call("GET", done, token, nil, 403) // runs:read on app 30 cannot read app 31.
	pending := submit()
	in["enabled"], in["revision"], in["all_apps"] = true, 1, true
	call("PUT", item, owner, in, 422)
	in["all_apps"], in["app_ids"], in["scopes"] = false, []string{}, []string{}
	in["app_scopes"] = map[string][]string{"30": {"agents:run"}, "31": {"runs:read"}}
	checkGrant(call("PUT", item, owner, in, 200))
	call("GET", agentsPath, token, nil, 403)
	call("POST", second, token, query, 403)
	if got := call("POST", workflowPath, token, query, 200); got["answer"] != "已发布 test" {
		t.Fatal("updated run grant did not take effect")
	}
	if got := call("GET", done, token, nil, 200); got["status"] != "succeeded" || got["answer"] != "已发布 test" {
		t.Fatal("updated result grant did not take effect")
	}
	process()
	if got := call("GET", pending, token, nil, 200); got["status"] != "failed" || got["error_code"] != "authorization_revoked" || got["answer"] != nil {
		t.Fatal("worker used a different app's run grant")
	}
	shared := gin.H{"name": "shared", "all_apps": true, "enabled": true, "revision": 2, "scopes": []string{"agents:read"}}
	updated := call("PUT", item, owner, shared, 200)
	if _, exists := updated["app_scopes"]; exists || updated["all_apps"] != true {
		t.Fatal("shared key retained per-app grants")
	}
	if agents := call("GET", agentsPath, token, nil, 200)["agents"].([]any); len(agents) != 2 {
		t.Fatal("shared catalog did not replace per-app grants")
	}
	call("POST", workflowPath, token, query, 403)
	call("GET", done, token, nil, 403)
}
