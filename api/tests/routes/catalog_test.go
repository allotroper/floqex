package routes_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/models/mcp"
	"github.com/allotroper/floqex/api/app/models/skills"
	"github.com/allotroper/floqex/api/app/models/workspace"
	"github.com/allotroper/floqex/api/app/services/admincatalog"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/site"
	"github.com/allotroper/floqex/api/routes"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestAdminWorkspaceCatalog(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	old := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = old; conn.Close() })
	if err = db.AutoMigrate(&site.AdminAccount{}, &site.AdminSession{}, &site.Settings{}, &workspace.Workspace{}, &skills.Skill{}, &skills.Version{}, &mcp.Connection{}, &mcp.Tool{}, &mcp.ToolVersion{}, &mcp.Credential{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	account := site.AdminAccount{ID: 21, Username: "operator"}
	for _, row := range []any{
		&account, &site.Settings{ID: 1, InitializedAt: &now},
		&skills.Skill{ID: "1", WorkspaceID: "10", OwnerID: "21", Scope: "workspace", Revision: 1, Draft: skills.Document{Name: "team draft"}},
		&skills.Skill{ID: "2", WorkspaceID: "10", OwnerID: "21", Scope: "personal", Draft: skills.Document{Name: "secret-personal"}},
		&skills.Skill{ID: "3", WorkspaceID: "10", OwnerID: "21", Scope: "workspace", Archived: true},
		&skills.Skill{ID: "4", WorkspaceID: "0", OwnerID: "0", Scope: "builtin"},
		&mcp.Connection{ID: "11", WorkspaceID: "10", Name: "first", Generation: 2, ServiceToken: "secret-token"},
		&mcp.Connection{ID: "12", WorkspaceID: "10", Name: "second"},
		&mcp.Connection{ID: "13", WorkspaceID: "0", Name: "platform", Enabled: true},
		&mcp.Tool{ID: "1", ConnectionID: "11", Name: "current", Generation: 2, Present: true, VersionID: "21"},
		&mcp.Tool{ID: "2", ConnectionID: "11", Name: "removed", Generation: 2, Present: false, VersionID: "22"},
		&mcp.Tool{ID: "3", ConnectionID: "11", Name: "obsolete", Generation: 1, Present: true, VersionID: "23"},
		&mcp.Tool{ID: "4", ConnectionID: "11", Name: "broken", Generation: 2, Present: true, VersionID: "21"},
		&mcp.ToolVersion{ID: "21", ToolID: "1", InputSchema: "{}"},
		&mcp.ToolVersion{ID: "22", ToolID: "2", InputSchema: "{}"},
		&mcp.ToolVersion{ID: "23", ToolID: "3", InputSchema: "{}"},
	} {
		if err = db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err = db.Exec("INSERT INTO workspaces(id,name,type) VALUES(10,'Design_%','custom'),(11,'DesignX','system'),(2100000000000000001,'研发','custom')").Error; err != nil {
		t.Fatal(err)
	}
	token, err := site.IssueSession(db, account)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	routes.RegisterAPIRoutes(router)
	get := func(path string, want int) string {
		t.Helper()
		req := httptest.NewRequest("GET", "/admin/v1/"+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want || rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), "secret-") {
			t.Fatalf("wrong status, cache header or leaked private data on %s (HTTP %d)", path, rec.Code)
		}
		return rec.Body.String()
	}
	list := func(query string) admincatalog.Page {
		t.Helper()
		raw := get("catalog/workspaces"+query, 200)
		var res struct {
			Status int
			Data   admincatalog.Page
		}
		if err := json.Unmarshal([]byte(raw), &res); err != nil || res.Status != 0 || res.Data.Items == nil {
			t.Fatal("invalid workspace page", err)
		}
		return res.Data
	}
	if page := list("?page=1&per_page=1"); page.Total != 3 || len(page.Items) != 1 || page.Items[0].ID != "2100000000000000001" {
		t.Fatalf("bad first page %+v", page)
	}
	if page := list("?page=2&per_page=1"); page.Total != 3 || len(page.Items) != 1 || page.Items[0].ID != "11" || page.Items[0].MCPCount != 0 || page.Items[0].SkillCount != 0 {
		t.Fatalf("missing empty workspace %+v", page)
	}
	for _, query := range []string{"?keyword=design_%25", "?keyword=10", "?workspace_id=10"} {
		page := list(query)
		if page.Total != 1 || len(page.Items) != 1 || page.Items[0] != (admincatalog.Workspace{ID: "10", Name: "Design_%", SkillCount: 1, MCPCount: 2, ToolCount: 1}) {
			t.Fatalf("wrong resource counts for %s: %+v", query, page)
		}
	}
	if page := list("?workspace_id=99"); page.Total != 0 || len(page.Items) != 0 {
		t.Fatal("unexpected workspace")
	}
	for _, q := range []string{"?page=0", "?per_page=101", "?workspace_id=0", "?workspace_id=01", "?keyword=%00", "?keyword=%ff"} {
		get("catalog/workspaces"+q, 422)
	}
	for _, id := range []string{"0", "-1", "010", "9223372036854775808", "99"} {
		for _, path := range []string{"/skills", "/mcp/connections"} {
			get("workspaces/"+id+path, 404)
		}
	}
	for _, path := range []string{"/skills", "/mcp/connections"} {
		get("workspaces/10"+path, 200)
	}
	if err := db.Exec("DELETE FROM workspaces WHERE id=10").Error; err != nil {
		t.Fatal(err)
	}
	get("workspaces/10/skills", 404)
	get("workspaces/10/mcp/connections", 404)
	if err := db.Exec("UPDATE admin_accounts SET session_version=session_version+1").Error; err != nil {
		t.Fatal(err)
	}
	get("catalog/workspaces", 401)
	get("workspaces/11/skills", 401)
}
