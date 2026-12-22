package mcp_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/allotroper/floqex/api/app/services/mcp"
	"github.com/gin-gonic/gin"
)

func (a fixture) forWorkspace(id string) *fixture {
	a.adminWorkspace = id
	return &a
}

func TestMCPWorkspaceAdminCatalog(t *testing.T) {
	f, system := systemCatalog(t)
	f.sql("INSERT INTO workspaces(id,name,type) VALUES(10,'A','custom'),(11,'B','custom')")
	f.requestAt("21", "", "GET", "/admin/v1/workspaces/10/mcp/connections", nil, 401, nil)
	for _, id := range []string{"0", "01", "-1", "99"} {
		system.forWorkspace(id).request("", "GET", "", nil, 404, nil)
	}
	admin, other := system.forWorkspace("10"), system.forWorkspace("11")
	builtin := system.review(system.sync(system.create("service")), "confirm")
	local := f.create("service")
	// The admin shares an ID with the owner of A, but is not a member of B.
	remote := other.review(other.sync(other.create("service")), "auto")
	var catalog mcp.Catalog
	admin.request("", "GET", "", nil, 200, &catalog)
	if !catalog.CanManage || len(catalog.Connections) != 1 || catalog.Connections[0].ID != local.ID || catalog.Connections[0].WorkspaceID != "10" || catalog.Connections[0].Scope != "workspace" || remote.WorkspaceID != "11" {
		t.Fatal("management catalog includes a shared or foreign connection")
	}
	admin.request("", "POST", "/"+local.ID+"/test", gin.H{"revision": local.Revision}, 200, nil)
	ownerPreview := f.preview(local)
	admin.request("", "POST", "/"+local.ID+"/sync", gin.H{"revision": local.Revision, "preview_id": ownerPreview.PreviewID}, 409, nil)
	local = admin.review(admin.sync(local), "confirm")
	if _, err := f.call("22", binding(local), json.RawMessage(arguments)); err != nil {
		t.Fatal("member cannot use newly reviewed local tool", err)
	}
	if _, err := mcp.ResolveWorkspaceTools(f.db, "10", binding(local)); err != nil {
		t.Fatal(err)
	}
	if _, err := mcp.ResolveWorkspaceTools(f.db, "10", binding(builtin)); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"0", "11"} {
		if _, err := mcp.ResolveWorkspaceTools(f.db, id, binding(local)); !errors.Is(err, mcp.ErrDenied) {
			t.Fatal("cross-workspace dependency resolved", err)
		}
	}
	operator := f.db.WithContext(mcp.WithWorkspaceAdmin(f.ctx, "10", "21"))
	if _, err := mcp.Resolve(operator, "10", "21", binding(local)); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("administration action authorized tool execution", err)
	}
	if _, err := mcp.List(operator, "11", "21"); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("target changed after authorization", err)
	}
	if _, err := mcp.List(f.db.WithContext(mcp.WithWorkspaceAdmin(f.ctx, "0", "21")), "0", "21"); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("workspace administrator entered the system catalog", err)
	}

	lists := f.s.lists
	for _, foreign := range []mcp.Connection{remote, builtin} {
		update := gin.H{"name": "hidden", "endpoint": endpoint, "enabled": false, "auth_mode": "service", "revision": foreign.Revision}
		admin.request("", "PUT", "/"+foreign.ID, update, 403, nil)
		for _, action := range []string{"test", "preview", "sync"} {
			admin.request("", "POST", "/"+foreign.ID+"/"+action, gin.H{"revision": foreign.Revision}, 403, nil)
		}
		change := gin.H{"revision": foreign.Revision, "policy": "deny", "enabled": false, "effect": "read"}
		admin.request("", "PUT", "/"+foreign.ID+"/tools/"+foreign.Tools[0].ID, change, 403, nil)
		change["revision"] = local.Revision
		admin.request("", "PUT", "/"+local.ID+"/tools/"+foreign.Tools[0].ID, change, 403, nil)
	}
	if f.s.lists != lists {
		t.Fatal("performed remote discovery for another workspace")
	}
	disable := gin.H{"name": local.Name, "auth_mode": "service", "endpoint": endpoint, "revision": local.Revision, "enabled": false}
	admin.request("", "PUT", "/"+local.ID, disable, 200, nil)
	admin.request("", "PUT", "/"+local.ID, disable, 409, nil)
	if _, err := mcp.Resolve(f.db, "10", "22", binding(local)); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("disabled tool remained available", err)
	}

	// Removing the workspace while discovery is running must prevent the write
	// even though the route middleware passed before the network call.
	preview := other.preview(remote)
	f.s.onList = func() { f.sql("DELETE FROM workspaces WHERE id=11") }
	other.request("", "POST", "/"+remote.ID+"/sync", gin.H{"revision": remote.Revision, "preview_id": preview.PreviewID}, 403, nil)
	f.sql("UPDATE admin_accounts SET session_version=session_version+1")
	admin.request("", "GET", "", nil, 401, nil)
}

func TestMCPWorkspaceAdminCredentials(t *testing.T) {
	f, system := systemCatalog(t)
	f.sql("INSERT INTO workspaces(id,name,type) VALUES(10,'A','custom'),(11,'B','custom')")
	admin, other := system.forWorkspace("10"), system.forWorkspace("11")
	local := admin.create("personal")
	path := "/" + local.ID + "/credential"
	put := func(token string) gin.H { return gin.H{"revision": local.Revision, "token": token} }
	f.request("21", "PUT", path, put("private-test-member"), 200, nil)
	var catalog mcp.Catalog
	admin.request("", "GET", "", nil, 200, &catalog)
	if len(catalog.Connections) != 1 || catalog.Connections[0].CredentialConfigured {
		t.Fatal("member credential visible to admin")
	}
	admin.request("", "POST", "/"+local.ID+"/test", gin.H{"revision": local.Revision}, 422, nil)
	admin.request("", "PUT", path, put("private-test-admin"), 200, &local)
	if !local.CredentialConfigured || local.WorkspaceID != "10" {
		t.Fatal("admin discovery credential not set")
	}
	local = admin.review(admin.sync(local), "confirm")
	if f.s.token != "private-test-admin" {
		t.Fatal("admin discovery used member token")
	}
	if _, err := f.call("21", binding(local), json.RawMessage(arguments)); err != nil || f.s.token != "private-test-member" {
		t.Fatal("admin credential replaced member token", err)
	}
	other.request("", "PUT", path, put(""), 403, nil)
	system.request("", "PUT", path, put(""), 403, nil)
	shared := system.create("personal")
	// A working shared connection is ordinarily writable for personal credentials,
	// but never through the wrong administration scope.
	system.request("", "PUT", "/"+shared.ID+"/credential", gin.H{"revision": shared.Revision, "token": "private-test-other"}, 200, &shared)
	shared = system.review(system.sync(shared), "confirm")
	admin.request("", "PUT", "/"+shared.ID+"/credential", gin.H{"revision": shared.Revision, "token": ""}, 403, nil)

	admin.request("", "PUT", path, put(""), 200, &local)
	if local.CredentialConfigured {
		t.Fatal("admin credential not cleared")
	}
	f.preview(local)
	if f.s.token != "private-test-member" {
		t.Fatal("admin removed member credential")
	}
	admin.request("", "PUT", path, put("private-test-replacement"), 200, nil)
	f.request("21", "PUT", path, put(""), 200, nil)
	admin.preview(local)
	if f.s.token != "private-test-replacement" {
		t.Fatal("member removed admin credential")
	}
	if err := mcp.CheckCredential(f.db, "10", "21", binding(local)); !errors.Is(err, mcp.ErrCredentialRequired) {
		t.Fatal("member borrowed discovery credential", err)
	}

	f.request("21", "PUT", path, put("private-test-replaced"), 200, nil)
	f.sql(`UPDATE mcp_credentials SET token=(SELECT token FROM mcp_credentials
		WHERE workspace_id=0 AND user_id=21 AND connection_id=?)
		WHERE workspace_id=10 AND user_id=21 AND connection_id=?`, local.ID, local.ID)
	if err := mcp.CheckCredential(f.db, "10", "21", binding(local)); !errors.Is(err, mcp.ErrDisabled) {
		t.Fatal("admin ciphertext accepted for a member with the same ID", err)
	}
	f.request("21", "PUT", "/"+local.ID, gin.H{"revision": local.Revision, "enabled": true, "auth_mode": "personal", "name": local.Name, "endpoint": endpoint + "/changed"}, 200, nil)
	var count int64
	if err := f.db.Table("mcp_credentials").Where("connection_id=?", local.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("endpoint change retained admin or member credentials", err)
	}
	system.preview(shared)
	if f.s.token != "private-test-other" {
		t.Fatal("reset cleared unrelated credentials")
	}
}
