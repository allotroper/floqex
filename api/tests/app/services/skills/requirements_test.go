package skills_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/allotroper/floqex/api/app/models/mcp"
	model "github.com/allotroper/floqex/api/app/models/skills"
	"github.com/allotroper/floqex/api/app/services/skills"
	"github.com/gin-gonic/gin"
)

func TestSkillRequiredTools(t *testing.T) {
	dialects(t, requiredTools)
}

func requiredTools(t *testing.T, f *fixture) {
	store := &guardedStore{}
	f.db = f.db.WithContext(skills.WithStore(t.Context(), store))
	for _, record := range []any{
		&mcp.Connection{ID: "80", WorkspaceID: "10", AuthMode: "personal", Enabled: true, Generation: 1},
		&mcp.Connection{ID: "81", WorkspaceID: "11", AuthMode: "service", Enabled: true, Generation: 1},
		&mcp.Tool{ID: "90", ConnectionID: "80", Generation: 1, Name: "list", VersionID: "190", Present: true},
		&mcp.Tool{ID: "91", ConnectionID: "80", Generation: 1, Name: "detail", VersionID: "191", Present: true},
		&mcp.Tool{ID: "92", ConnectionID: "81", Generation: 1, Name: "other", VersionID: "192", Present: true},
		&mcp.ToolVersion{ID: "190", ToolID: "90", InputSchema: `{"type":"object"}`, Policy: "confirm", Effect: "read", Enabled: true},
		&mcp.ToolVersion{ID: "191", ToolID: "91", InputSchema: `{"type":"object"}`, Policy: "admin", Effect: "write", Enabled: true},
		&mcp.ToolVersion{ID: "192", ToolID: "92", InputSchema: `{"type":"object"}`, Policy: "auto", Effect: "read", Enabled: true},
	} {
		if err := f.db.Create(record).Error; err != nil {
			t.Fatal(err)
		}
	}
	create := func(ids []string) (skills.Skill, error) {
		return skills.MemberLibrary(f.db, "10", "22").Create(skills.Personal, skills.Content{Name: "review", Description: "review", Body: "review", RequiredToolIDs: ids})
	}
	for _, ids := range [][]string{{"90", "90"}, {"091"}, {"0"}, {"-1"}, {"tool"}, make([]string, 17)} {
		if _, err := create(ids); !errors.Is(err, skills.ErrInvalid) {
			t.Fatal("invalid requirements accepted", ids, err)
		}
	}
	for _, id := range []string{"92", "93"} {
		draft, err := create([]string{id})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = skills.MemberLibrary(f.db, "10", "22").Publish(draft.ID, 1); !errors.Is(err, skills.ErrRequiredTool) {
			t.Fatal("foreign or absent dependency accepted", id, err)
		}
	}
	ids := []string{"91", "90"}
	s, err := create(ids)
	if err != nil {
		t.Fatal(err)
	}
	edit := gin.H{"name": "review", "description": "review", "body": "changed", "files": gin.H{}, "revision": 1}
	f.request("22", "PUT", "/"+s.ID, edit, 422, nil)
	set := func(q string) {
		t.Helper()
		if err := f.db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		"UPDATE mcp_tool_versions SET policy='deny' WHERE id=191",
		"UPDATE mcp_tool_versions SET policy='admin',enabled=false WHERE id=191",
	} {
		set(q)
		if _, err = skills.MemberLibrary(f.db, "10", "22").Publish(s.ID, 1); !errors.Is(err, skills.ErrRequiredTool) {
			t.Fatal("disabled dependency accepted", err)
		}
	}
	set("UPDATE mcp_tool_versions SET enabled=true WHERE id=191")
	store.onPut = func() { set("UPDATE mcp_connections SET enabled=false WHERE id=80") }
	if _, err = skills.MemberLibrary(f.db, "10", "22").Publish(s.ID, 1); !errors.Is(err, skills.ErrRequiredTool) || store.deleted != 1 {
		t.Fatal("mid-flight revocation ignored", err)
	}
	store.onPut = nil
	set("UPDATE mcp_connections SET enabled=true WHERE id=80")
	// Publishing checks the definition without attempting to use personal credentials.
	s, err = skills.MemberLibrary(f.db, "10", "22").Publish(s.ID, 1)
	if err != nil || !slices.Equal(s.RequiredToolIDs, ids) {
		t.Fatal("ordered requirements lost", s, err)
	}
	var catalog skills.Catalog
	f.request("22", "GET", "", nil, 200, &catalog)
	if !slices.ContainsFunc(catalog.Skills, func(item skills.Skill) bool { return item.ID == s.ID && slices.Equal(item.RequiredToolIDs, ids) }) {
		t.Fatal("catalog missing requirements")
	}
	var shared skills.Skill
	f.request("22", "POST", "/"+s.ID+"/submit", gin.H{"revision": 2}, 200, &shared)
	var detail skills.Detail
	f.request("21", "GET", "/"+shared.ID, nil, 200, &detail)
	if detail.Draft == nil || !slices.Equal(detail.Draft.RequiredToolIDs, ids) {
		t.Fatal("requirements lost during review")
	}
	edit["revision"] = 3
	f.request("22", "PUT", "/"+s.ID, edit, 422, nil)
	edit["required_tool_ids"] = []string{}
	f.request("22", "PUT", "/"+s.ID, edit, 200, nil)
	latest, err := skills.MemberLibrary(f.db, "10", "22").Publish(s.ID, 4)
	if err != nil || len(latest.RequiredToolIDs) != 0 {
		t.Fatal("explicit clear ignored", err)
	}
	b := []skills.Binding{{SkillID: s.ID, VersionID: s.VersionID}}
	for _, read := range []bool{false, true} {
		op := skills.Inspect
		if read {
			op = skills.Resolve
		}
		items, err := op(f.db, "10", "22", b, true)
		if err != nil || len(items) != 1 || !slices.Equal(items[0].RequiredToolIDs, ids) {
			t.Fatal("old dependencies changed", items, err)
		}
	}
	if err := f.db.Model(&model.Version{}).Where("id=?", s.VersionID).Update("required_tool_ids", "[]").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := skills.Resolve(f.db, "10", "22", b, true); !errors.Is(err, skills.ErrStorage) {
		t.Fatal("tampered metadata accepted", err)
	}
}
