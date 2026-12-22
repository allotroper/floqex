package workflowruntime_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/models/core_app_workflow"
	svc "github.com/allotroper/floqex/api/app/services/workflow"
	rt "github.com/allotroper/floqex/api/app/services/workflowruntime"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const graphA = `{
 "nodes":[
  {"id":"10000001","slug":"start","async":true,"inputs":{"data":[
    {"name":"text","type":"string"},
    {"name":"conversation_id","type":"string"},
    {"name":"amount","type":"int","required":true},
    {"name":"guarantee","type":"bool","required":true,"value":false},
    {"name":"payments","type":"array"},
    {"name":"memo","type":"string","required":true}
  ]}},
  {"id":"10000002","slug":"output_message","inputs":{"data":[
    {"name":"answer","type":"string","value":"A {{10000001.text}}"},
    {"name":"undeclared","type":"string","value":"private"}
  ]},"return_fields":[
    {"name":"amount","type":"int","source":"node","node_id":"10000001","field":"amount"},
    {"name":"guarantee","type":"bool","source":"node","node_id":"10000001","field":"guarantee"},
    {"name":"payments","type":"array","source":"node","node_id":"10000001","field":"payments"},
    {"name":"memo","type":"string","source":"node","node_id":"10000001","field":"memo"},
    {"name":"rate","type":"float","source":"constant","value":0.125},
    {"name":"detail","type":"object","source":"constant","value":{"key":"{{10000001.text}}","missing":null}}
  ]}
 ],"edges":[{"from_node_id":"10000001","to_node_id":"10000002"}]
}`

func published(t *testing.T) (*gorm.DB, core_app.CoreApp, rt.Request) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sql.SetMaxOpenConns(1)
	prev, node := database.DB, snowflake.Node
	database.DB = db
	snowflake.InitSnowflakeNode()
	t.Cleanup(func() { sql.Close(); database.DB = prev; snowflake.Node = node })
	if err = db.AutoMigrate(&core_app.CoreApp{}, &core_app_workflow.CoreAppWorkflow{}, &core_app_release.CoreAppRelease{}, &core_app_release.Version{}); err != nil {
		t.Fatal(err)
	}
	a := core_app.CoreApp{BaseModel: models.BaseModel{ID: "21"}, WorkspaceId: "31", Name: "合同提取", Mode: core_app.AppModeWorkflow}
	if err = db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = svc.SaveAppWorkflow(a, "41", json.RawMessage(graphA)); err != nil {
		t.Fatal(err)
	}
	r, err := svc.PublishAppWorkflow(a, "41")
	if err != nil || r.VersionID == nil {
		t.Fatalf("publish %v", err)
	}
	return db, a, rt.Request{WorkspaceID: "31", AppID: "21", UserID: "41", MemberID: "41", ConversationID: "51", RunID: "61", VersionID: *r.VersionID,
		Text: "{{10000002.answer}}", Inputs: map[string]any{"amount": 0, "memo": "", "payments": []any{false, float64(0), nil}}, MemoryScope: "harness:plaza:41:71"}
}

func TestWorkflowSnapshotExecution(t *testing.T) {
	db, a, in := published(t)
	if _, err := svc.SaveAppWorkflow(a, "41", json.RawMessage(strings.Replace(graphA, "A {{", "B {{", 1))); err != nil {
		t.Fatal(err)
	}
	draft, err := svc.GetAppWorkflow(a)
	if err != nil {
		t.Fatal(err)
	}
	// The stored draft still has all six declarations after a fresh load.
	g, err := draft.GraphData.Clone()
	if err != nil {
		t.Fatal(err)
	}
	inputs := workflow.UpsertInput(nil, "text", "demo")
	for key, v := range in.Inputs {
		workflow.UpsertInput(inputs, key, v)
	}
	workflow.AssignStartNodeInputs(g, workflow.UpsertInput(inputs, "guarantee", false))
	r := workflow.RunGraph(t.Context(), *g, workflow.RunOption{}, nil)
	if r.Err != nil || len(r.Fields) != 6 || workflow.AssistantOutputText(*g, r) != "B demo" {
		t.Fatalf("draft: %+v", r)
	}
	spec, err := rt.Inspect(db, "31", "21", "")
	if err != nil || spec.VersionID != in.VersionID || spec.Writes || len(spec.Inputs) != 4 || !spec.Inputs[1].HasDefault || spec.Inputs[1].Required || len(spec.Outputs) != 6 {
		t.Fatalf("spec: %+v %v", spec, err)
	}
	if err = rt.ValidateInputs(spec, in.Inputs); err != nil {
		t.Fatal(err)
	}
	got, err := rt.Execute(t.Context(), db, in)
	want := map[string]any{"amount": int64(0), "guarantee": false, "payments": in.Inputs["payments"], "memo": "", "rate": 0.125, "detail": map[string]any{"key": "{{10000001.text}}", "missing": nil}}
	if err != nil || got.Text != "A "+in.Text || !reflect.DeepEqual(got.Fields, want) {
		t.Fatalf("published: %+v %v", got, err)
	}
	if len(in.Inputs) != 3 {
		t.Fatal("execution modified caller inputs")
	}
	versionB, err := svc.PublishAppWorkflow(a, "41")
	if err != nil || versionB.VersionID == nil || *versionB.VersionID == in.VersionID {
		t.Fatalf("publish B: %v", err)
	}
	list, err := rt.Catalog(db, "31")
	if err != nil || len(list) != 1 || list[0].VersionID != *versionB.VersionID {
		t.Fatalf("catalog: %+v %v", list, err)
	}
	refs := map[string]rt.Spec{spec.VersionID: spec, list[0].VersionID: list[0]}
	if err := rt.CheckVersions(db, in.WorkspaceID, refs); err != nil {
		t.Fatalf("active A and B: %v", err)
	}
	if err := rt.CheckVersions(db, "32", refs); !errors.Is(err, rt.ErrConfiguration) {
		t.Fatalf("wrong workspace: %v", err)
	}
	spec.AppID = "99"
	refs[spec.VersionID] = spec
	if err := rt.CheckVersions(db, in.WorkspaceID, refs); !errors.Is(err, rt.ErrConfiguration) {
		t.Fatalf("changed app: %v", err)
	}
	in.Text = "second"
	in.Inputs["guarantee"] = true
	got, err = rt.Execute(t.Context(), db, in)
	if err != nil || got.Text != "A second" || got.Fields["guarantee"] != true {
		t.Fatalf("pinned A: %+v %v", got, err)
	}
	in.VersionID = *versionB.VersionID
	got, err = rt.Execute(t.Context(), db, in)
	if err != nil || got.Text != "B second" {
		t.Fatalf("latest B: %+v %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if out, err := rt.Execute(ctx, db, in); !errors.Is(err, context.Canceled) || out.Text != "" || out.Fields != nil {
		t.Fatalf("canceled: %+v %v", out, err)
	}
	delete(in.Inputs, "payments")
	if out, err := rt.Execute(t.Context(), db, in); !errors.Is(err, rt.ErrRun) || out.Text != "" || out.Fields != nil {
		t.Fatalf("missing source: %+v %v", out, err)
	}
}

func TestWorkflowSnapshotAuthorization(t *testing.T) {
	db, a, in := published(t)
	for _, bad := range []map[string]any{
		{"memo": ""}, {"amount": nil, "memo": ""}, {"amount": false, "memo": ""}, {"amount": 1.1, "memo": ""},
		{"amount": 0, "memo": "", "conversation_id": "99"}, {"amount": 0, "memo": "", "text": "override"},
		{"amount": 0, "memo": "", "guarantee": "false"}, {"amount": 0, "memo": "", "user_id": "99"},
	} {
		request := in
		request.Inputs = bad
		var fieldErr rt.InputError
		if _, err := rt.Execute(t.Context(), db, request); !errors.As(err, &fieldErr) {
			t.Fatalf("accepted invalid parameters: %v", err)
		}
	}
	for _, ids := range [][3]string{{"32", "21", in.VersionID}, {"31", "22", in.VersionID}, {"31", "21", "91"}} {
		if _, err := rt.Inspect(db, ids[0], ids[1], ids[2]); !errors.Is(err, rt.ErrConfiguration) {
			t.Fatalf("wrong parent: %v", err)
		}
	}
	writeGraph := strings.Replace(graphA, `{"id":"10000001"`, `{"id":"10000003","slug":"memory_write"},{"id":"10000001"`, 1)
	if _, err := svc.SaveAppWorkflow(a, "41", json.RawMessage(writeGraph)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishAppWorkflow(a, "41"); err != nil {
		t.Fatal(err)
	}
	if spec, err := rt.Inspect(db, "31", "21", ""); err != nil || !spec.Writes {
		t.Fatalf("write graph: %+v %v", spec, err)
	}
	// A stale or disabled release must never authorize an old pinned snapshot.
	for _, sql := range []string{
		"UPDATE core_app_releases SET enabled=false",
		"UPDATE core_app_releases SET enabled=true,mode='harness'",
		"UPDATE core_app_releases SET mode='',version_id=999",
		"UPDATE core_app_releases SET version_id=NULL",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
		if err := rt.CheckVersions(db, in.WorkspaceID, map[string]rt.Spec{in.VersionID: {AppID: in.AppID, VersionID: in.VersionID}}); !errors.Is(err, rt.ErrConfiguration) {
			t.Fatalf("revoked dependency: %v", err)
		}
		if _, err := rt.Execute(t.Context(), db, in); !errors.Is(err, rt.ErrConfiguration) {
			t.Fatalf("revoked release: %v", err)
		}
		if rows, err := rt.Catalog(db, "31"); err != nil || len(rows) != 0 {
			t.Fatalf("catalog exposed revoked release: %v", err)
		}
	}
}
