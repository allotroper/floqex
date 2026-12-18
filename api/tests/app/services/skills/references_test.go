package skills_test

import (
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/services/skills"
)

func TestSkillReferences(t *testing.T) {
	dialects(t, references)
}

func references(t *testing.T, f *fixture) {
	query := func(q string, args ...any) {
		t.Helper()
		if err := f.db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	query(`INSERT INTO core_apps (id,workspace_id,user_id,name,mode) VALUES
		(30,10,21,'mine','harness'),(31,10,22,'published','workflow'),(32,10,21,'editor','workflow'),
		(33,10,22,'private','harness'),(34,10,22,'disabled','workflow'),(35,11,23,'outside','workflow'),
		(36,10,21,'unrelated','workflow'),(37,10,22,'mismatch','harness'),(38,10,22,'superseded','harness')`)
	root := `{"root_role":{"skill_bindings":[{"skill_id":"1001","version_id":"100101"}]}}`
	child := `{"roles":[{"skill_bindings":[{"skill_id":"1001","follow_latest":true}]}]}`
	workflow := `{"nodes":[{"slug":"llm","skill_bindings":[{"skill_id":"1001","version_id":"100101"}]}]}`
	release := `{"workflow":{"graph":` + workflow + `}}`
	query("INSERT INTO harness_drafts (app_id,workspace_id,revision,config) VALUES (30,10,1,?),(33,10,1,?)", root, root)
	query("INSERT INTO core_app_versions (id,app_id,workspace_id,mode,snapshot) VALUES (40,30,10,'harness',?),(41,38,10,'harness',?),(42,38,10,'harness','{}')", child, child)
	query("INSERT INTO core_app_workflows (id,workspace_id,app_id,type,graph) VALUES (50,10,31,'draft',?),(51,10,32,'draft',?),(52,10,36,'draft',?)", workflow, workflow, strings.Replace(workflow, "llm", "start", 1))
	query(`INSERT INTO core_app_releases (id,workspace_id,app_id,mode,enabled,override_configs,version_id) VALUES
		(60,10,30,'harness',true,NULL,40),(61,10,31,'workflow',true,?,NULL),
		(62,10,34,'workflow',false,?,NULL),(63,11,35,'workflow',true,?,NULL),
		(64,10,37,'harness',true,NULL,40),(65,10,38,'harness',true,NULL,42)`, release, release, release)
	var got skills.Usage
	f.request("21", "GET", "/1001/references", nil, 200, &got)
	want := []skills.Reference{
		{AppID: "32", Name: "editor", Mode: "workflow", Draft: true, Owned: true},
		{AppID: "31", Name: "published", Mode: "workflow", Published: true},
		{AppID: "30", Name: "mine", Mode: "harness", Draft: true, Published: true, Owned: true},
	}
	if got.Truncated || len(got.Items) != len(want) {
		t.Fatalf("unexpected references: %+v", got)
	}
	for i, item := range want {
		if got.Items[i] != item {
			t.Fatalf("unexpected reference: got %+v, want %+v", got.Items[i], item)
		}
	}
	f.request("24", "GET", "/1001/references", nil, 200, &got)
	if len(got.Items) != 2 || got.Items[0].Draft || got.Items[1].Draft || got.Items[0].Owned || got.Items[1].Owned {
		t.Fatalf("manager received others' drafts: %+v", got)
	}
	f.request("23", "GET", "/1001/references", nil, 403, nil)
	personal, err := skills.CreateAgentDraft(f.db, "10", "21", "review", "example", "task")
	if err != nil {
		t.Fatal(err)
	}
	f.request("21", "GET", "/"+personal+"/references", nil, 403, nil)
	s, err := skills.MemberLibrary(f.db, "10", "21").Create(skills.Workspace, skills.Content{Name: "summary", Description: "notes", Body: "example"})
	if err != nil {
		t.Fatal(err)
	}
	f.request("22", "GET", "/"+s.ID+"/references", nil, 403, nil)
	s, err = skills.MemberLibrary(f.db, "10", "21").Publish(s.ID, s.Revision)
	if err != nil {
		t.Fatal(err)
	}
	query("UPDATE harness_drafts SET config=? WHERE app_id=30", strings.Replace(root, `"1001"`, `"`+s.ID+`"`, 1))
	f.request("21", "GET", "/"+s.ID+"/references", nil, 200, &got)
	if len(got.Items) != 1 || !got.Items[0].Draft || got.Items[0].Published {
		t.Fatalf("workspace draft missing: %+v", got)
	}
	query("UPDATE harness_drafts SET config=? WHERE app_id=30", root+strings.Repeat(" ", 1<<20))
	f.request("21", "GET", "/1001/references", nil, 200, &got)
	if !got.Truncated {
		t.Fatal("oversized configuration should be marked partial")
	}
}
