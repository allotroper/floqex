package mcp_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/allotroper/floqex/api/app/http/controllers/admin"
	controller "github.com/allotroper/floqex/api/app/http/controllers/api/v1/mcp"
	"github.com/allotroper/floqex/api/app/services/mcp"
	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
	"github.com/allotroper/floqex/api/library/site"
	"github.com/gin-gonic/gin"
)

// Both clients use the same database. Deliberately collide the admin ID with a
// workspace owner to verify that personal discovery and execution stay separate.
func systemCatalog(t *testing.T) (workspace, platform *fixture) {
	t.Helper()
	f := setup(t)
	g := f.r.Group("/admin/v1", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
	}, admin.RequireAdmin, admin.RequirePasswordChanged, admin.RequireSetup)
	controller.RegisterAdmin(g)
	controller.RegisterWorkspaceAdmin(g.Group("/workspaces/:workspace_id", admin.RequireCatalogWorkspace))
	account := site.AdminAccount{ID: 21, Username: "site", MustChangePassword: true}
	if err := f.db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	token, err := site.IssueSession(f.db, account)
	if err != nil {
		t.Fatal(err)
	}
	a := *f
	a.adminToken = token
	f.requestAt("21", "", "GET", "/admin/v1/mcp/connections", nil, 401, nil)
	a.request("", "GET", "", nil, 403, nil)
	f.sql("UPDATE admin_accounts SET must_change_password=false")
	f.sql("UPDATE system_settings SET initialized_at=NULL")
	a.request("", "GET", "", nil, 403, nil)
	f.sql("UPDATE system_settings SET initialized_at=CURRENT_TIMESTAMP")
	return f, &a
}

func TestMCPSystemCatalog(t *testing.T) {
	f, a := systemCatalog(t)
	f.requestAt("21", a.adminToken, "GET", "/v1/workspace/0/mcp/connections", nil, 403, nil)
	if _, err := mcp.List(f.db, "0", "21"); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("reserved workspace accepted without an admin session")
	}
	f.request("21", "POST", "", gin.H{"scope": "builtin", "name": "fake", "endpoint": endpoint, "auth_mode": "service", "enabled": true}, 422, nil)
	assertHidden := func() {
		t.Helper()
		var catalog mcp.Catalog
		f.request("21", "GET", "", nil, 200, &catalog)
		if len(catalog.Connections) != 0 {
			t.Fatal("unavailable system connection shown in workspace")
		}
	}
	c := a.create("service")
	if c.Scope != "builtin" || !c.CredentialConfigured || c.Endpoint != endpoint {
		t.Fatal("wrong admin connection")
	}
	assertHidden()
	a.s.tools = append(a.s.tools, mcpclient.Tool{Name: "unreviewed", InputSchema: json.RawMessage(schema)})
	c = a.sync(c)
	assertHidden()
	if _, err := mcp.ResolveSystem(f.db, binding(c)); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("unreviewed tool accepted for a system skill")
	}
	c = a.review(c, "deny")
	assertHidden()
	c = a.review(c, "confirm")
	b := binding(c)
	if v, err := mcp.ResolveSystem(f.db, b); err != nil || v.Policy != "confirm" {
		t.Fatalf("system dependency resolution failed: %v", err)
	}
	for _, uid := range []string{"21", "22", "24"} {
		var catalog mcp.Catalog
		f.request(uid, "GET", "", nil, 200, &catalog)
		if len(catalog.Connections) != 1 {
			t.Fatalf("expected one platform connection for %s", uid)
		}
		row := catalog.Connections[0]
		if row.Scope != "builtin" || row.Endpoint != "" || row.CredentialConfigured || len(row.Tools) != 1 || binding(row) != b {
			t.Fatal("wrong platform projection")
		}
	}
	if _, err := mcp.Resolve(f.db, "11", "23", b); err != nil {
		t.Fatal(err)
	}
	if _, err := mcp.Resolve(f.db, "11", "22", b); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("nonmember access")
	}
	if _, err := mcp.Resolve(f.db, "0", "21", b); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("reserved execution scope")
	}
	if _, err := f.call("22", b, json.RawMessage(arguments)); err != nil || f.s.token != "private-test-team" {
		t.Fatal("platform service credential not used", err)
	}
	update := gin.H{"name": c.Name, "endpoint": endpoint, "auth_mode": "service", "enabled": false, "revision": c.Revision}
	f.request("21", "PUT", "/"+c.ID, update, 403, nil)
	f.request("21", "PUT", "/"+c.ID+"/tools/"+b.ToolID, gin.H{"revision": c.Revision, "enabled": true, "policy": "auto", "effect": "read"}, 403, nil)
	for _, action := range []string{"test", "preview", "sync"} {
		f.request("21", "POST", "/"+c.ID+"/"+action, gin.H{"revision": c.Revision}, 403, nil)
	}
	// A platform suspension after remote discovery must prevent dispatch.
	f.s.onList = func() {
		// Removing the host from the server allowlist must not prevent
		// administrators from withdrawing an already published connection.
		if _, err := mcp.SetDomainPolicy(f.db, 0, "allowlist", []string{"other.example"}); err != nil {
			t.Fatal(err)
		}
		a.request("", "PUT", "/"+c.ID, update, 200, &c)
		update["revision"], update["enabled"] = c.Revision, true
		a.request("", "PUT", "/"+c.ID, update, 422, nil)
		if _, err := mcp.SetDomainPolicy(f.db, 1, "allowlist", []string{"test.example"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.call("22", b, json.RawMessage(arguments)); !errors.Is(err, mcp.ErrDenied) || f.s.calls != 1 {
		t.Fatal("suspended tool dispatched", err)
	}
	f.s.onList = nil
	assertHidden()
	if _, err := mcp.ResolveSystem(f.db, b); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("disabled dependency resolved")
	}
	local := f.review(f.sync(f.create("service")), "auto")
	if _, err := mcp.ResolveSystem(f.db, binding(local)); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("workspace tool bound to platform skill")
	}
	a.request("", "PUT", "/"+local.ID, update, 403, nil)
	var all mcp.Catalog
	a.request("", "GET", "", nil, 200, &all)
	if !all.CanManage || len(all.Connections) != 1 || all.Connections[0].ID != c.ID || len(all.Connections[0].Tools) != 2 || all.Connections[0].Enabled {
		t.Fatal("admin catalog included workspace items or lost unpublished tools")
	}
	f.sql("UPDATE admin_accounts SET session_version=session_version+1")
	a.request("", "GET", "", nil, 401, nil)
}

func TestMCPSystemCredentials(t *testing.T) {
	f, a := systemCatalog(t)
	f.sql("INSERT INTO workspace_has_users(id,workspace_id,user_id,role) VALUES(5,11,21,'member')")
	c := a.create("personal")
	path := "/" + c.ID + "/credential"
	put := func(token string) gin.H { return gin.H{"token": token, "revision": c.Revision} }
	a.request("", "PUT", path, put("private-test-discovery"), 200, &c)
	f.request("21", "PUT", path, put("private-test-forbidden"), 403, nil)
	c = a.review(a.sync(c), "admin")
	b := binding(c)
	if f.s.token != "private-test-discovery" {
		t.Fatal("wrong platform discovery principal")
	}
	if err := mcp.CheckCredential(f.db, "10", "21", b); !errors.Is(err, mcp.ErrCredentialRequired) {
		t.Fatal("admin credential used by member", err)
	}
	var result mcp.Connection
	f.request("21", "PUT", path, put("private-test-own"), 200, &result)
	if result.Scope != "builtin" || !result.CredentialConfigured || result.Endpoint != "" || result.Revision != c.Revision {
		t.Fatal("credential response exposed admin state")
	}
	if _, err := f.call("21", b, json.RawMessage(arguments)); err != nil || f.s.token != "private-test-own" {
		t.Fatal("wrong member principal", err)
	}
	for _, ids := range [][2]string{{"10", "22"}, {"11", "21"}} {
		if err := mcp.CheckCredential(f.db, ids[0], ids[1], b); !errors.Is(err, mcp.ErrCredentialRequired) {
			t.Fatal("cross-principal token reuse", err)
		}
	}
	f.requestAt("21", "", "PUT", "/v1/workspace/11/mcp/connections"+path, put("private-test-other"), 200, nil)
	f.sql("UPDATE mcp_credentials SET token=(SELECT token FROM mcp_credentials WHERE workspace_id=11 AND user_id=21) WHERE workspace_id=10 AND user_id=21")
	if err := mcp.CheckCredential(f.db, "10", "21", b); !errors.Is(err, mcp.ErrDisabled) {
		t.Fatal("transplanted workspace token accepted", err)
	}
	f.request("21", "PUT", path, put(""), 200, &result)
	if result.CredentialConfigured {
		t.Fatal("credential not cleared")
	}
	a.preview(c)
	if f.s.token != "private-test-discovery" {
		t.Fatal("member overwrote admin discovery credentials")
	}
	if err := mcp.CheckCredential(f.db, "11", "21", b); err != nil {
		t.Fatal("clearing one workspace cleared another", err)
	}
	a.request("", "PUT", "/"+c.ID, gin.H{"name": c.Name, "endpoint": endpoint + "/new", "auth_mode": "personal", "enabled": true, "revision": c.Revision}, 200, &c)
	var count int64
	if err := f.db.Table("mcp_credentials").Where("connection_id=?", c.ID).Count(&count).Error; err != nil || count != 0 || c.CredentialConfigured || len(c.Tools) != 0 {
		t.Fatal("endpoint change retained credentials or review", err)
	}
}
