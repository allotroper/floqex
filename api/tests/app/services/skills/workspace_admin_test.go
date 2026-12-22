package skills_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	model "github.com/allotroper/floqex/api/app/models/skills"
	"github.com/allotroper/floqex/api/app/services/skills"
	"github.com/gin-gonic/gin"
)

func TestWorkspaceAdminSkills(t *testing.T) {
	dialects(t, func(t *testing.T, f *fixture) {
		system := adminFixture(t, f)
		admin, other := *system, *system
		admin.adminWorkspace, other.adminWorkspace = "10", "11"
		// The admin account and ordinary workspace owner share numeric ID 21.
		// Only the latter may see their private draft.
		var private, team, external skills.Skill
		f.request("21", "POST", "", gin.H{"scope": "personal", "name": "private", "description": "test", "body": "private"}, 200, &private)
		f.request("21", "POST", "", gin.H{"scope": "workspace", "name": "team", "description": "test", "body": "shared draft"}, 200, &team)
		other.request("", "POST", "", gin.H{"name": "outside", "description": "test", "body": "other"}, 200, &external)
		if external.WorkspaceID != "11" || external.Scope != skills.Workspace {
			t.Fatal("incorrect workspace on creation")
		}
		var catalog skills.Catalog
		admin.request("", "GET", "", nil, 200, &catalog)
		if !catalog.CanManage || len(catalog.Skills) != 1 || catalog.Skills[0].ID != team.ID || catalog.Skills[0].WorkspaceID != "10" || !catalog.Skills[0].HasDraft {
			t.Fatal("workspace catalog leaked or omitted a skill")
		}
		for _, id := range []string{private.ID, external.ID, "1001"} {
			path := "/" + id
			admin.request("", "GET", path, nil, 403, nil)
			admin.request("", "PUT", path, gin.H{"name": "changed", "description": "test", "body": "changed", "files": gin.H{}, "revision": 1}, 403, nil)
			admin.request("", "POST", path+"/publish", gin.H{"revision": 1}, 403, nil)
			admin.request("", "PUT", path+"/enabled", gin.H{"enabled": false, "revision": 1}, 403, nil)
			admin.request("", "DELETE", path+"?revision=1", nil, 403, nil)
		}
		system.request("", "GET", "/"+team.ID, nil, 403, nil)
		other.request("", "GET", "/"+team.ID, nil, 403, nil)
		for _, field := range []string{"scope", "workspace_id", "owner_id"} {
			admin.request("", "POST", "", gin.H{"name": "invalid", "description": "test", "body": "invalid", field: "11"}, 422, nil)
		}
		for _, id := range []string{"0", "010", "12"} {
			missing := admin
			missing.adminWorkspace = id
			missing.request("", "POST", "", gin.H{"name": "invalid", "description": "test", "body": "invalid"}, 404, nil)
		}
		path := "/" + team.ID
		admin.request("", "POST", path+"/publish", gin.H{"revision": 1}, 200, &team)
		pinned := skills.Binding{SkillID: team.ID, VersionID: team.VersionID}
		if !team.Enabled || team.WorkspaceID != "10" || team.HasDraft {
			t.Fatal("unpublished team skill")
		}
		update := gin.H{"name": "edited", "description": "test", "body": "revision two", "files": gin.H{}, "revision": 2}
		admin.request("", "PUT", path, update, 200, &team)
		admin.request("", "PUT", path, update, 409, nil)
		var detail skills.Detail
		f.request("22", "GET", path, nil, 200, &detail)
		if detail.Draft != nil || detail.Published == nil || detail.Published.Body != "shared draft" {
			t.Fatal("draft leaked to a member")
		}
		admin.request("", "GET", path, nil, 200, &detail)
		if detail.Draft == nil || detail.Draft.Body != "revision two" || detail.Skill.WorkspaceID != "10" {
			t.Fatal("admin cannot see team draft")
		}
		admin.request("", "POST", path+"/publish", gin.H{"revision": 3}, 200, &team)
		old, err := skills.Resolve(f.db, "10", "22", []skills.Binding{pinned}, false)
		if err != nil || len(old) != 1 || old[0].Body != "shared draft" || pinned.VersionID == team.VersionID {
			t.Fatal("pinned release changed", err)
		}
		admin.request("", "PUT", path+"/enabled", gin.H{"enabled": false, "revision": 4}, 200, &team)
		if team.Enabled || team.WorkspaceID != "10" {
			t.Fatal("failed to disable team skill")
		}
		if _, err = skills.Resolve(f.db, "10", "22", []skills.Binding{pinned}, false); !errors.Is(err, skills.ErrDenied) {
			t.Fatal("disabled release resolved", err)
		}
		admin.request("", "PUT", path+"/enabled", gin.H{"enabled": true, "revision": 5}, 200, &team)
		admin.request("", "DELETE", path+"?revision=6", nil, 200, &team)
		admin.request("", "GET", path, nil, 403, nil)
		var saved model.Skill
		if err = f.db.Where("id=?", team.ID).Take(&saved).Error; err != nil || saved.OwnerID != "21" || !saved.Archived {
			t.Fatal("site admin changed original ownership or did not archive", err)
		}

		// New team resources have no public member as their creator. Both
		// library paths must address the same private object across releases.
		var imported skills.Skill
		admin.request("", "POST", "/import", archive(t, file{"SKILL.md", markdown, 0}), 200, &imported)
		if imported.WorkspaceID != "10" || imported.Scope != skills.Workspace || imported.Source != "import" || imported.Enabled {
			t.Fatal("incorrect team import")
		}
		if err = f.db.Model(&model.Skill{}).Where("id=?", imported.ID).Select("owner_id").Scan(&saved.OwnerID).Error; err != nil || saved.OwnerID != "0" {
			t.Fatal("site admin impersonated a member", err)
		}
		path = "/" + imported.ID
		admin.request("", "POST", path+"/publish", gin.H{"revision": 1}, 200, &imported)
		f.request("22", "GET", path, nil, 200, nil)
		f.request("22", "PUT", path, update, 403, nil)
		f.request("24", "PUT", path, update, 200, nil)
		f.request("24", "POST", path+"/publish", gin.H{"revision": 3}, 200, &imported)
		detail = skills.Detail{}
		admin.request("", "GET", path, nil, 200, &detail)
		if detail.Published == nil || detail.Published.Body != "revision two" {
			t.Fatal("workspace publication unavailable to site admin")
		}
		b := []skills.Binding{{SkillID: imported.ID, VersionID: imported.VersionID}}
		if _, err = skills.Resolve(f.db, "11", "22", b, false); !errors.Is(err, skills.ErrDenied) {
			t.Fatal("wrong workspace resolved imported release", err)
		}

		// A personal-mode tool is only a dependency, the admin does not need
		// a member credential. A foreign workspace tool must never be accepted.
		seedSkillTools(t, f, "personal")
		deps := []string{"90", "91"}
		in := gin.H{"name": "tools", "description": "test", "body": "test", "required_tool_ids": deps, "files": gin.H{
			"references/a.md": strings.Repeat("a", 24<<10), "references/b.md": strings.Repeat("b", 24<<10), "references/c.md": strings.Repeat("c", 24<<10),
		}}
		var draft skills.Skill
		other.request("", "POST", "", in, 200, &draft)
		other.request("", "POST", "/"+draft.ID+"/publish", gin.H{"revision": 1}, 422, nil)
		admin.request("", "POST", "", in, 200, &draft)
		admin.request("", "POST", "/"+draft.ID+"/publish", gin.H{"revision": 1}, 200, &draft)
		if !slices.Equal(draft.RequiredToolIDs, deps) {
			t.Fatal("shared tool dependencies lost")
		}

		// Simulate the target workspace being removed between the upload
		// and the publishing transaction.
		store := &guardedStore{onPut: func() {
			if err := f.db.Exec("DELETE FROM workspaces WHERE id=11").Error; err != nil {
				t.Fatal(err)
			}
		}}
		other.db = f.db.WithContext(skills.WithStore(t.Context(), store))
		other.request("", "POST", "/"+external.ID+"/publish", gin.H{"revision": 1}, 403, nil)
		if store.deleted != 1 {
			t.Fatal("upload was not discarded")
		}
	})
}
