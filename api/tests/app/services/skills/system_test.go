package skills_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/models/mcp"
	"github.com/allotroper/floqex/api/app/services/skills"
	"github.com/allotroper/floqex/api/library/site"
	"github.com/allotroper/floqex/api/routes"
	"github.com/gin-gonic/gin"
)

func adminFixture(t *testing.T, f *fixture) *fixture {
	t.Helper()
	a := *f
	a.router = gin.New()
	routes.RegisterAPIRoutes(a.router)
	if err := f.db.Exec("UPDATE system_settings SET initialized_at=CURRENT_TIMESTAMP").Error; err != nil {
		t.Fatal(err)
	}
	account := site.AdminAccount{ID: 21, Username: "operator"}
	if err := f.db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	token, err := site.IssueSession(f.db, account)
	if err != nil {
		t.Fatal(err)
	}
	a.adminToken = token
	return &a
}

func TestSystemSkillCatalog(t *testing.T) {
	dialects(t, func(t *testing.T, f *fixture) {
		admin := adminFixture(t, f)
		var catalog skills.Catalog
		admin.request("", "GET", "", nil, 200, &catalog)
		if !catalog.CanManage || len(catalog.Skills) != 2 {
			t.Fatal("missing migrated releases")
		}
		denied := func(id string, version string) {
			t.Helper()
			f.request("21", "GET", "/"+id, nil, 403, nil)
			f.request("21", "GET", "/"+id+"/references", nil, 403, nil)
			for _, b := range []skills.Binding{{SkillID: id, VersionID: version}, {SkillID: id, FollowLatest: true}} {
				for _, resolve := range []bool{false, true} {
					op := skills.Inspect
					if resolve {
						op = skills.Resolve
					}
					if _, err := op(f.db, "10", "21", []skills.Binding{b}, false); !errors.Is(err, skills.ErrDenied) {
						t.Fatal("unavailable skill resolved", err)
					}
				}
			}
		}
		for _, row := range catalog.Skills {
			f.request("21", "PUT", "/"+row.ID+"/enabled", gin.H{"enabled": false, "revision": 1}, 403, nil)
			f.request("21", "DELETE", "/"+row.ID+"?revision=1", nil, 403, nil)
			admin.request("", "PUT", "/"+row.ID+"/enabled", gin.H{"enabled": false, "revision": 1}, 200, nil)
			denied(row.ID, row.VersionID)
		}
		f.request("21", "GET", "", nil, 200, &catalog)
		if catalog.Skills == nil || len(catalog.Skills) != 0 {
			t.Fatal("fixed catalog returned after disabling all system skills")
		}
		if _, err := skills.MemberLibrary(f.db, "0", "21").Get("1001"); !errors.Is(err, skills.ErrDenied) {
			t.Fatal("workspace 0 treated as administrator")
		}
		admin.request("", "PUT", "/1001/enabled", gin.H{"enabled": true, "revision": 2}, 200, nil)
		draft := gin.H{"revision": 3, "name": "new title", "description": "example", "body": "new version", "files": gin.H{"scripts/check.py": "def main(args): return args"}}
		admin.request("", "PUT", "/1001", draft, 200, nil)
		admin.request("", "PUT", "/1001", draft, 409, nil)
		f.request("21", "PUT", "/1001", draft, 403, nil)
		f.request("21", "POST", "/1001/publish", gin.H{"revision": 4}, 403, nil)
		var detail skills.Detail
		f.request("21", "GET", "/1001", nil, 200, &detail)
		if detail.Draft != nil || detail.Skill.HasDraft || detail.Skill.VersionID != "100101" || detail.Published == nil || !strings.Contains(detail.Published.Body, "验收条件") {
			t.Fatal("unpublished edit leaked or changed original release")
		}
		var s skills.Skill
		admin.request("", "POST", "/1001/publish", gin.H{"revision": 4}, 200, &s)
		if !s.Enabled || s.VersionID == "100101" || s.HasDraft || s.Name != "new title" {
			t.Fatal("publication did not replace active version")
		}
		for _, b := range []skills.Binding{{SkillID: s.ID, VersionID: "100101"}, {SkillID: s.ID, FollowLatest: true}} {
			r, err := skills.Resolve(f.db, "11", "23", []skills.Binding{b}, false)
			if err != nil || len(r) != 1 || r[0].Scope != skills.Builtin {
				t.Fatal("system release unavailable in second workspace", err)
			}
			if b.FollowLatest {
				if r[0].Binding.VersionID != s.VersionID || r[0].Body != "new version" || r[0].Files["scripts/check.py"] == "" {
					t.Fatal("did not follow new release")
				}
			} else if !strings.Contains(r[0].Body, "验收条件") {
				t.Fatal("old binding drifted")
			}
		}
		admin.request("", "DELETE", "/1001?revision=5", nil, 200, nil)
		denied("1001", "100101")
		admin.request("", "GET", "/1001", nil, 403, nil)
		local := gin.H{"scope": "workspace", "name": "local", "description": "test", "body": "local"}
		f.request("21", "POST", "", local, 200, &s)
		admin.request("", "GET", "/"+s.ID, nil, 403, nil)
		admin.request("", "DELETE", "/"+s.ID+"?revision=1", nil, 403, nil)
		admin.request("", "POST", "", local, 422, nil)
		local["scope"] = "builtin"
		f.request("21", "POST", "", local, 422, nil)
		delete(local, "scope")
		local["files"] = gin.H{"references/a.md": strings.Repeat("a", 24<<10), "references/b.md": strings.Repeat("b", 24<<10), "references/c.md": strings.Repeat("c", 24<<10)}
		admin.request("", "POST", "", local, 200, &s)
		if s.Scope != skills.Builtin || s.Source != skills.Builtin || s.Enabled || !s.HasDraft {
			t.Fatal("wrong system draft")
		}
		denied(s.ID, "100101")
		admin.request("", "POST", "/import", archive(t, file{"SKILL.md", markdown, 0}), 200, &s)
		if s.Scope != skills.Builtin || s.Enabled || s.Name != "review" {
			t.Fatal("import published without review")
		}
		admin.request("", "GET", "", nil, 200, &catalog)
		if len(catalog.Skills) != 3 {
			t.Fatal("wrong admin catalog after archive and import")
		}
		if err := f.db.Exec("UPDATE admin_accounts SET session_version=session_version+1").Error; err != nil {
			t.Fatal(err)
		}
		admin.request("", "GET", "", nil, 401, nil)
	})
}

func seedSkillTools(t *testing.T, f *fixture, localAuth string) {
	t.Helper()
	for _, record := range []any{
		&mcp.Connection{ID: "80", WorkspaceID: "10", AuthMode: localAuth, Enabled: true, Generation: 1},
		&mcp.Connection{ID: "81", WorkspaceID: "0", AuthMode: "service", Enabled: true, Generation: 1},
		&mcp.Tool{ID: "90", ConnectionID: "80", Generation: 1, Name: "local", VersionID: "190", Present: true},
		&mcp.Tool{ID: "91", ConnectionID: "81", Generation: 1, Name: "system", VersionID: "191", Present: true},
		&mcp.ToolVersion{ID: "190", ToolID: "90", InputSchema: `{"type":"object"}`, Policy: "auto", Effect: "read", Enabled: true},
		&mcp.ToolVersion{ID: "191", ToolID: "91", InputSchema: `{"type":"object"}`, Policy: "confirm", Effect: "read", Enabled: true},
	} {
		if err := f.db.Create(record).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func TestSystemSkillDependencies(t *testing.T) {
	dialects(t, func(t *testing.T, f *fixture) {
		seedSkillTools(t, f, "service")
		sys := skills.SystemLibrary(f.db)
		local := skills.MemberLibrary(f.db, "10", "21")
		c := skills.Content{Name: "example", Description: "example", Body: "text", RequiredToolIDs: []string{"90"}}
		s, err := sys.Create("", c)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = sys.Publish(s.ID, s.Revision); !errors.Is(err, skills.ErrRequiredTool) {
			t.Fatal("published system skill bound to private workspace tool", err)
		}
		c.RequiredToolIDs = []string{"91"}
		for _, l := range []skills.Library{sys, local} {
			scope := ""
			if l == local {
				scope = skills.Workspace
			}
			s, err = l.Create(scope, c)
			if err != nil {
				t.Fatal(err)
			}
			s, err = l.Publish(s.ID, s.Revision)
			if err != nil || !slices.Equal(s.RequiredToolIDs, c.RequiredToolIDs) {
				t.Fatal("cannot depend on reviewed system tool", err)
			}
		}
		if err = f.db.Exec("UPDATE mcp_connections SET enabled=false WHERE id=81").Error; err != nil {
			t.Fatal(err)
		}
		if _, err = local.SetEnabled(s.ID, s.Revision, true); !errors.Is(err, skills.ErrRequiredTool) {
			t.Fatal("disabled system dependency accepted", err)
		}
	})
}
