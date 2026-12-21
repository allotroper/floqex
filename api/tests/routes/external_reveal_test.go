package routes_test

import (
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestExternalKeyReveal(t *testing.T) {
	testWorkflowDatabases(t, func(t *testing.T, dialect gorm.Dialector) {
		router, db, owner, member := externalRouterDB(t, dialect)
		call := externalCalls(t, router)
		in := gin.H{"name": "供应商", "all_apps": true, "scopes": []string{"agents:read"}}
		created := call("POST", keyPath, owner, in, 201)
		key, token := created["key"].(map[string]any), created["secret"].(string)
		id := key["id"].(string)
		item := keyPath + "/" + id
		reveal := item + "/reveal"
		if len(token) <= 12 || !strings.HasPrefix(token, "flq_") || key["masked_key"] != token[:12]+"…" || key["has_secret"] != true || key["can_reveal"] != true {
			t.Fatal("invalid creation response")
		}
		checkList := func(user string, hasSecret, canReveal bool) {
			t.Helper()
			keys := call("GET", keyPath, user, nil, 200)["keys"].([]any)
			if len(keys) != 1 {
				t.Fatal("unexpected number of keys")
			}
			row := keys[0].(map[string]any)
			if row["id"] != id || row["has_secret"] != hasSecret || row["can_reveal"] != canReveal ||
				row["masked_key"] != key["masked_key"] || row["secret"] != nil {
				t.Fatal("incorrect list visibility")
			}
		}
		checkReveal := func(revision int) {
			t.Helper()
			out := call("POST", reveal, owner, gin.H{"revision": revision}, 200)
			if len(out) != 3 || out["id"] != id || out["revision"] != float64(revision) || out["secret"] != token {
				t.Fatal("reveal returned the wrong credential or metadata")
			}
		}
		checkList(owner, true, true)
		checkReveal(1)
		first := gin.H{"revision": 1}
		call("POST", reveal, "", first, 401)
		call("POST", reveal, token, first, 401)
		call("POST", reveal, member, first, 403)
		call("POST", reveal, owner, gin.H{}, 422)
		call("POST", reveal, owner, gin.H{"revision": 1, "issuer_id": "20"}, 400)
		if err := db.Exec("UPDATE workspace_has_users SET role='manager' WHERE id=2").Error; err != nil {
			t.Fatal(err)
		}
		checkList(member, true, false)
		call("POST", reveal, member, first, 403)
		in["revision"], in["enabled"] = 1, false
		disabled := call("PUT", item, member, in, 200)
		if disabled["can_reveal"] != false || disabled["has_secret"] != true || disabled["enabled"] != false {
			t.Fatal("manager disable changed reveal permissions")
		}
		call("POST", reveal, owner, first, 409)
		call("GET", agentsPath, token, nil, 401)
		checkList(owner, true, true)
		checkReveal(2)
		second := gin.H{"revision": 2}
		const env = "APPENV_API_KEY_ENCRYPTION_KEY"
		original := os.Getenv(env)
		t.Setenv(env, strings.Repeat("z", 32))
		call("POST", reveal, owner, second, 503)
		call("POST", reveal, member, second, 403)
		t.Setenv(env, "invalid")
		call("POST", keyPath, owner, gin.H{"name": "new", "all_apps": true, "scopes": []string{"agents:run"}}, 503)
		t.Setenv(env, original)
		checkReveal(2)
		if err := db.Exec("UPDATE api_keys SET secret_ciphertext=NULL WHERE id=?", id).Error; err != nil {
			t.Fatal(err)
		}
		checkList(owner, false, false)
		call("POST", reveal, owner, second, 422)
		call("POST", reveal, member, second, 403)
		call("DELETE", item+"?revision=2", owner, nil, 200)
		call("POST", reveal, owner, second, 404)
	})
}
