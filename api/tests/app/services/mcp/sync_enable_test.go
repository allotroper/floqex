package mcp_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/allotroper/floqex/api/app/services/mcp"
	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
	"github.com/gin-gonic/gin"
)

func (f *fixture) syncAndEnable(c mcp.Connection, p mcp.Preview) mcp.Connection {
	f.t.Helper()
	var next mcp.Connection
	f.request("21", "POST", "/"+c.ID+"/sync", gin.H{"revision": c.Revision, "preview_id": p.PreviewID, "enable_added": true}, 200, &next)
	if next.Revision != c.Revision+1 || len(next.Tools) != p.Unchanged+len(p.Added)+len(p.Changed) {
		f.t.Fatal("expected a single catalog revision with all discovered tools")
	}
	for _, tool := range next.Tools {
		if slices.Contains(p.Added, tool.Name) && (!tool.Enabled || tool.Effect != "write" || (tool.Policy != "confirm" && tool.Policy != "admin")) {
			f.t.Fatal("synchronized tool is unavailable", tool.Name)
		}
	}
	return next
}

func discoveredTools(names ...string) []mcpclient.Tool {
	var tools []mcpclient.Tool
	for _, name := range names {
		tools = append(tools, mcpclient.Tool{Name: name, InputSchema: json.RawMessage(schema)})
	}
	return tools
}

func TestMCPSyncEnableAdded(t *testing.T) {
	f := setup(t)
	f.s.tools = discoveredTools("d", "b", "a", "c")
	c := f.create("service")
	p := f.preview(c)
	if p.Unchanged != 0 || !slices.Equal(p.Added, []string{"a", "b", "c", "d"}) {
		t.Fatal("unexpected initial preview", p)
	}
	path := "/" + c.ID + "/sync"
	body := gin.H{"revision": c.Revision, "preview_id": p.PreviewID, "enable_added": true}
	f.request("22", "POST", path, body, 403, nil)
	f.request("24", "POST", path, body, 409, nil)
	body["enable_added"] = "true"
	f.request("21", "POST", path, body, 422, nil)
	got := f.syncAndEnable(c, p)
	for _, tool := range got.Tools {
		if tool.Policy != "confirm" {
			t.Fatal("new tools should require confirmation")
		}
	}
	body["enable_added"] = true
	f.request("21", "POST", path, body, 409, nil)
	if after := f.preview(got); len(after.Added) != 0 || after.Unchanged != 4 {
		t.Fatal("already synced tools were treated as new", after)
	}
}

func TestMCPSyncEnablePolicies(t *testing.T) {
	f := setup(t)
	f.s.tools = discoveredTools("auto", "blocked", "changed", "disabled", "locked", "removed", "returning")
	c := f.sync(f.create("service"))
	for i, policy := range []string{"auto", "deny", "auto", "auto", "admin", "confirm", "admin"} {
		tool := c.Tools[i]
		var next mcp.Connection
		f.request("21", "PUT", "/"+c.ID+"/tools/"+tool.ID, gin.H{"revision": c.Revision, "enabled": tool.Name != "disabled" && tool.Name != "locked", "policy": policy, "effect": "read"}, 200, &next)
		c = next
	}
	original := c.Tools
	f.s.tools = f.s.tools[:6]
	c = f.sync(c)
	f.s.tools = discoveredTools("auto", "blocked", "changed", "disabled", "locked", "new", "returning")
	f.s.tools[2].Description = "updated"
	p := f.preview(c)
	if !slices.Equal(p.Added, []string{"new", "returning"}) ||
		!slices.Equal(p.Removed, []string{"removed"}) || !slices.Equal(p.Changed, []string{"changed"}) || p.Unchanged != 4 {
		t.Fatal("wrong tools in batch", p)
	}
	got := f.syncAndEnable(c, p)
	for i, tool := range got.Tools {
		switch tool.Name {
		case "new":
			if tool.Policy != "confirm" {
				t.Fatal("new tool did not require confirmation")
			}
		case "returning":
			if tool.Policy != "admin" || tool.ID != original[i].ID {
				t.Fatal("returning tool lost its review requirement")
			}
		case "changed":
			if tool.Enabled || tool.Policy != "deny" || tool.Effect != "write" || tool.ID != original[i].ID || tool.VersionID == original[i].VersionID {
				t.Fatal("changed tool must require a fresh review")
			}
		case "auto", "blocked", "disabled", "locked":
			old := original[i]
			if tool.ID != old.ID || tool.VersionID != old.VersionID || tool.Enabled != old.Enabled || tool.Policy != old.Policy || tool.Effect != old.Effect {
				t.Fatal("batch modified an existing tool", tool.Name)
			}
		default:
			t.Fatal("unexpected tool", tool.Name)
		}
	}
}

func TestMCPSyncEnableRollback(t *testing.T) {
	f := setup(t)
	f.s.tools = discoveredTools("a", "b")
	c := f.create("service")
	p := f.preview(c)
	body := gin.H{"revision": c.Revision, "preview_id": p.PreviewID, "enable_added": true}
	path := "/" + c.ID + "/sync"
	f.s.tools[1].Description = "drift"
	f.request("21", "POST", path, body, 409, nil)
	f.s.tools[1].Description = ""
	f.sql("CREATE TRIGGER fail_second BEFORE INSERT ON mcp_tools WHEN NEW.name='b' BEGIN SELECT RAISE(ABORT,'injected'); END")
	f.request("21", "POST", path, body, 500, nil)
	f.sql("DROP TRIGGER fail_second")
	if after := f.preview(c); after.PreviewID != p.PreviewID || !slices.Equal(after.Added, p.Added) {
		t.Fatal("failed batch partially enabled tools", after)
	}
	var count int64
	if err := f.db.Table("mcp_tool_versions").Count(&count).Error; err != nil || count != 0 {
		t.Fatal("failed batch left an orphan version", count, err)
	}
}

func TestMCPSyncEnableAdmin(t *testing.T) {
	f, system := systemCatalog(t)
	f.sql("INSERT INTO workspaces(id,name,type) VALUES(10,'team','custom')")
	for _, admin := range []*fixture{system, system.forWorkspace("10")} {
		f.s.tools = discoveredTools("a", "b", "c", "d")
		c := admin.create("service")
		p := admin.preview(c)
		var ordinary mcp.Connection
		admin.request("", "POST", "/"+c.ID+"/sync", gin.H{"revision": c.Revision, "preview_id": p.PreviewID, "enable_added": false}, 200, &ordinary)
		p = admin.preview(ordinary)
		if len(p.Added) != 0 || p.Unchanged != 4 {
			t.Fatal("disabled tools must not be treated as additions")
		}
		// A client sending the flag despite an empty list cannot change prior choices.
		got := admin.syncAndEnable(ordinary, p)
		for i, tool := range got.Tools {
			if tool.Enabled || tool.Policy != "deny" || tool.VersionID != ordinary.Tools[i].VersionID {
				t.Fatal("sync changed an already synced disabled tool")
			}
		}
		f.s.tools = append(f.s.tools, discoveredTools("new")...)
		got = admin.syncAndEnable(got, admin.preview(got))
		if len(got.Tools) != 5 || got.Tools[4].Policy != "confirm" || got.Tools[0].Enabled {
			t.Fatal("wrong scope of enable_added")
		}
	}
}
