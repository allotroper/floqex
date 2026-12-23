package app_test

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	controller "github.com/allotroper/floqex/api/app/http/controllers/api/v1/app"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/models/core_app_workflow"
	"github.com/allotroper/floqex/api/app/models/harnessconfig"
	"github.com/allotroper/floqex/api/app/models/user"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/intent_recognition"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/knowledge_base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/memory_read"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/memory_write"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/output_message"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/start"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
	"github.com/allotroper/floqex/api/library/paginator"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const workspaceID = "100000000000001"
const currentUserID = "200000000000001"

func setup(t *testing.T) *gin.Engine {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	oldDB, oldNode := database.DB, snowflake.Node
	t.Cleanup(func() {
		database.DB, snowflake.Node = oldDB, oldNode
		conn.Close()
	})
	database.DB = db
	snowflake.InitSnowflakeNode()
	if err := db.AutoMigrate(&core_app.CoreApp{}, &core_app_workflow.CoreAppWorkflow{},
		&user.User{}, &harnessconfig.Draft{}, &core_app_release.CoreAppRelease{}); err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	apps := r.Group("/v1/workspace/:workspace_id/apps", func(c *gin.Context) {
		c.Set("current_user", user.User{BaseModel: models.BaseModel{ID: currentUserID}})
		c.Set("current_user_id", currentUserID)
	})
	apps.POST("", new(controller.AppController).Store)
	apps.GET("", new(controller.AppController).Show)
	apps.GET("/:app_id/workflows/draws", new(controller.WorkflowController).Show)
	apps.POST("/:app_id/workflows/draws", new(controller.WorkflowController).Store)
	return r
}

func call(t *testing.T, r *gin.Engine, method, path, body string, want int, data any) {
	t.Helper()
	req := httptest.NewRequest(method, "/v1/workspace/"+workspaceID+"/apps"+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("%s %s got HTTP %d, want %d", method, req.URL.Path, rec.Code, want)
	}
	resp := struct {
		Status int `json:"status"`
		Data   any `json:"data"`
	}{Data: data}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if (resp.Status == 0) != (want < 400) {
		t.Fatalf("%s %s got business status %d for HTTP %d", method, req.URL.Path, resp.Status, want)
	}
	if strings.Contains(rec.Body.String(), "draft rejected") {
		t.Fatal("response exposed a database error")
	}
}

type appListPage struct {
	Apps  []core_app.CoreApp
	Pager paginator.Paging
}

func insertAppFixture(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := database.DB.Exec(sql, args...).Error; err != nil {
		t.Fatal(err)
	}
}

func TestFilterAppsByMode(t *testing.T) {
	t.Setenv("paging.url_query_page", "page")
	r := setup(t)
	const other = "100000000000002"
	apps := []core_app.CoreApp{
		{WorkspaceId: workspaceID, Mode: "normal"},
		{WorkspaceId: workspaceID, Mode: "harness"},
	}
	for range 15 {
		apps = append(apps, core_app.CoreApp{WorkspaceId: workspaceID, Mode: "workflow"}, core_app.CoreApp{WorkspaceId: workspaceID, Mode: "harness"})
	}
	apps = append(apps, core_app.CoreApp{WorkspaceId: other, Mode: "workflow"}, core_app.CoreApp{WorkspaceId: other, Mode: "harness"})
	if err := database.DB.Create(&apps).Error; err != nil {
		t.Fatal(err)
	}

	for _, query := range []string{"", "?mode="} {
		var all appListPage
		call(t, r, "GET", query, "", 200, &all)
		if all.Pager.TotalCount != 32 || all.Pager.TotalPage != 3 || len(all.Apps) != 15 {
			t.Fatalf("unfiltered %q: %+v, %d apps", query, all.Pager, len(all.Apps))
		}
	}
	for mode, last := range map[string]string{"harness": "harness", "workflow": "normal"} {
		t.Run(mode, func(t *testing.T) {
			var first, second appListPage
			query := "?mode=" + mode
			call(t, r, "GET", query+"&WorkspaceId="+other, "", 200, &first)
			if first.Pager.TotalCount != 16 || first.Pager.TotalPage != 2 || len(first.Apps) != 15 {
				t.Fatalf("filtered page: %+v, %d apps", first.Pager, len(first.Apps))
			}
			for _, app := range first.Apps {
				if app.WorkspaceId != workspaceID || app.Mode != mode {
					t.Fatalf("unexpected app: %+v", app)
				}
			}
			base := "/v1/workspace/" + workspaceID + "/apps"
			call(t, r, "GET", strings.TrimPrefix(first.Pager.NextPageURL, base), "", 200, &second)
			if second.Pager.CurrentPage != 2 || len(second.Apps) != 1 || second.Apps[0].Mode != last ||
				second.Apps[0].WorkspaceId != workspaceID || second.Pager.PrevPageURL != base+query+"&page=1" {
				t.Fatalf("unexpected second page: %+v", second)
			}
		})
	}
	call(t, r, "GET", "?mode=invalid", "", 422, nil)
}

func TestAppListSearchAndSort(t *testing.T) {
	t.Setenv("paging.url_query_page", "page")
	r := setup(t)
	at := func(hour int) time.Time { return time.Date(2026, 12, 1, hour, 0, 0, 0, time.UTC) }
	const name = "文案 FoO%_! 模板"
	for id := 1; id <= 16; id++ {
		created := at(2)
		if id <= 2 {
			created = at(1)
		} else if id == 3 {
			created = at(3)
		}
		insertAppFixture(t, "INSERT INTO core_apps(id,workspace_id,user_id,mode,name,created_at,updated_at) VALUES(?,?,?,'workflow',?,?,?)",
			id, workspaceID, currentUserID, name, created, created)
	}
	// 同名但不同分类、仅描述匹配、通配符或转义符被误解析时都不应命中。
	for i, other := range []string{"FooX_!", "Foo%X!", "Foo%_", "无关"} {
		insertAppFixture(t, "INSERT INTO core_apps(id,workspace_id,mode,name,description) VALUES(?,?,'workflow',?,?)", 20+i, workspaceID, other, name)
	}
	insertAppFixture(t, "INSERT INTO core_apps(id,workspace_id,mode,name) VALUES(30,?,'harness',?)", workspaceID, name)
	insertAppFixture(t, "INSERT INTO core_app_workflows(id,workspace_id,app_id,created_at,updated_at) VALUES(1,?,1,?,?)", workspaceID, at(1), at(5))
	insertAppFixture(t, "INSERT INTO core_app_releases(id,workspace_id,app_id,mode,last_release_at) VALUES(2,?,2,'workflow',?)", workspaceID, at(4))

	for _, sort := range []string{"", "created_at", "updated_at"} {
		t.Run("sort="+sort, func(t *testing.T) {
			query := "?mode=workflow&q=" + url.QueryEscape("  foo%_!  ")
			if sort != "" {
				query += "&sort=" + sort
			}
			var first, second appListPage
			call(t, r, "GET", query, "", 200, &first)
			if first.Pager.TotalCount != 16 || first.Pager.TotalPage != 2 || len(first.Apps) != 15 {
				t.Fatalf("filtered page: %+v, %d apps", first.Pager, len(first.Apps))
			}
			call(t, r, "GET", strings.TrimPrefix(first.Pager.NextPageURL, "/v1/workspace/"+workspaceID+"/apps"), "", 200, &second)
			var ids []string
			for _, app := range append(first.Apps, second.Apps...) {
				ids = append(ids, app.ID)
			}
			want := "3 16 15 14 13 12 11 10 9 8 7 6 5 4 2 1"
			if sort == "updated_at" {
				want = "1 2 3 16 15 14 13 12 11 10 9 8 7 6 5 4"
			}
			if got := strings.Join(ids, " "); got != want {
				t.Errorf("order across pages: %s, want %s", got, want)
			}
		})
	}
	call(t, r, "GET", "?sort=invalid", "", 422, nil)
}

func TestAppListPublished(t *testing.T) {
	r := setup(t)
	const otherSpace = "100000000000002"
	want := map[string]bool{}
	for _, tc := range []struct {
		id, mode, releaseMode, space string
		enabled, published           bool
	}{
		{"1", "workflow", "workflow", workspaceID, true, true},
		{"2", "workflow", "", workspaceID, true, true},
		{"3", "harness", "harness", workspaceID, true, true},
		{"4", "harness", "workflow", workspaceID, true, false},
		{"5", "workflow", "workflow", otherSpace, true, false},
		{"6", "workflow", "workflow", workspaceID, false, false},
		{"7", "workflow", "", "", false, false},
	} {
		insertAppFixture(t, "INSERT INTO core_apps(id,workspace_id,mode) VALUES(?,?,?)", tc.id, workspaceID, tc.mode)
		if tc.space != "" {
			insertAppFixture(t, "INSERT INTO core_app_releases(id,workspace_id,app_id,mode,enabled) VALUES(?,?,?,?,?)",
				tc.id, tc.space, tc.id, tc.releaseMode, tc.enabled)
		}
		want[tc.id] = tc.published
	}
	var result struct {
		Apps []struct {
			ID        string
			Published *bool
		}
	}
	call(t, r, "GET", "", "", 200, &result)
	if len(result.Apps) != len(want) {
		t.Fatalf("got %d apps, want %d", len(result.Apps), len(want))
	}
	for _, app := range result.Apps {
		expected, ok := want[app.ID]
		if !ok || app.Published == nil || *app.Published != expected {
			t.Errorf("app %s: expected published=%t", app.ID, expected)
		}
		delete(want, app.ID)
	}
}

func TestAppListUpdateTime(t *testing.T) {
	r := setup(t)
	at := func(hour int) time.Time { return time.Date(2026, 12, 1, hour, 0, 0, 0, time.UTC) }
	const otherSpace = "100000000000002"
	authors := map[string]string{currentUserID: "创建者", "200000000000002": "其他成员"}
	for id, name := range authors {
		insertAppFixture(t, "INSERT INTO users(id,name) VALUES(?,?)", id, name)
	}
	want := map[string]int{}
	for _, tc := range []struct {
		id, mode, owner, space string
		draft, release, latest int
	}{
		{"11", "workflow", currentUserID, workspaceID, 3, 4, 4},
		{"12", "workflow", currentUserID, workspaceID, 5, 4, 5},
		{"13", "harness", currentUserID, workspaceID, 5, 4, 5},
		{"14", "harness", "200000000000002", workspaceID, 6, 4, 4}, // 私有草稿仅创建者可见。
		{"15", "harness", currentUserID, otherSpace, 9, 9, 2},
		{"16", "workflow", currentUserID, workspaceID, 1, 1, 2},
		{"17", "workflow", "200000000000002", workspaceID, 6, 4, 4},
		{"18", "harness", currentUserID, workspaceID, 3, 4, 4},
	} {
		insertAppFixture(t, "INSERT INTO core_apps(id,workspace_id,user_id,mode,created_at,updated_at) VALUES(?,?,?,?,?,?)",
			tc.id, workspaceID, tc.owner, tc.mode, at(0), at(2))
		if tc.mode == "workflow" {
			insertAppFixture(t, "INSERT INTO core_app_workflows(id,workspace_id,app_id,created_at,updated_at) VALUES(?,?,?,?,?)",
				tc.id, tc.space, tc.id, at(0), at(tc.draft))
		} else {
			insertAppFixture(t, "INSERT INTO harness_drafts(workspace_id,app_id,revision,config,updated_at) VALUES(?,?,2,'{}',?)",
				tc.space, tc.id, at(tc.draft))
		}
		insertAppFixture(t, "INSERT INTO core_app_releases(id,workspace_id,app_id,mode,last_release_at,updated_at) VALUES(?,?,?,?,?,?)",
			tc.id, tc.space, tc.id, tc.mode, at(tc.release), at(8))
		want[tc.id] = tc.latest
	}
	insertAppFixture(t, "INSERT INTO core_app_workflows(id,workspace_id,app_id,created_at,updated_at) VALUES(19,?,11,?,?)", otherSpace, at(0), at(9))
	// 未绑定 workflow_id 的旧工作流有多份草稿，列表只应返回一条且按最近一次保存排序。
	insertAppFixture(t, "INSERT INTO core_app_workflows(id,workspace_id,app_id,created_at,updated_at) VALUES(20,?,12,?,?)", workspaceID, at(0), at(3))

	var result appListPage
	call(t, r, "GET", "?sort=updated_at", "", 200, &result)
	if len(result.Apps) != len(want) {
		t.Fatalf("got %d apps, want %d", len(result.Apps), len(want))
	}
	for i, app := range result.Apps {
		if app.UserId == nil || app.CreatorName == "" || app.CreatorName != authors[*app.UserId] {
			t.Errorf("app %s: unexpected creator %q", app.ID, app.CreatorName)
		}
		if i > 0 && want[result.Apps[i-1].ID] < want[app.ID] {
			t.Errorf("app %s sorted before newer app %s", result.Apps[i-1].ID, app.ID)
		}
		if app.CreatedAt == nil || app.UpdatedAt == nil || !app.CreatedAt.Equal(at(0)) || !app.UpdatedAt.Equal(at(want[app.ID])) {
			t.Errorf("app %s: created %v, updated %v, want %v", app.ID, app.CreatedAt, app.UpdatedAt, at(want[app.ID]))
		}
	}
	var count int64
	if err := database.DB.Model(&core_app.CoreApp{}).Where("updated_at = ?", at(2)).Count(&count).Error; err != nil || count != int64(len(want)) {
		t.Fatalf("list changed stored timestamps: %d unchanged, err %v", count, err)
	}
}

func TestWorkflowOpenAndSaveUpdateTime(t *testing.T) {
	r := setup(t)
	created := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	now := created
	database.DB.NowFunc = func() time.Time { return now }
	var app core_app.CoreApp
	call(t, r, "POST", "", `{"mode":"workflow","name":"空白"}`, 201, &app)
	checkTime := func(want time.Time) {
		t.Helper()
		var page struct{ Apps []core_app.CoreApp }
		call(t, r, "GET", "?mode=workflow", "", 200, &page)
		if len(page.Apps) != 1 || page.Apps[0].UpdatedAt == nil || !page.Apps[0].UpdatedAt.Equal(want) {
			t.Fatalf("unexpected workflow list update time, want %v, got %+v", want, page.Apps)
		}
	}
	now = created.Add(24 * time.Hour)
	path := "/" + app.ID + "/workflows/draws"
	var draft core_app_workflow.CoreAppWorkflow
	call(t, r, "GET", path, "", 200, &draft)
	checkTime(created)
	now = now.Add(time.Hour)
	body, err := json.Marshal(map[string]any{"graph": draft.GraphData})
	if err != nil {
		t.Fatal(err)
	}
	call(t, r, "POST", path, string(body), 200, nil)
	checkTime(now)
}

func TestCreateWorkflowTemplate(t *testing.T) {
	r := setup(t)
	for _, body := range []string{
		`{"mode":"workflow","name":"空白"}`,
		`{"mode":"workflow","name":"空白","workflow_template":""}`,
	} {
		var app core_app.CoreApp
		call(t, r, "POST", "", body, 201, &app)
		if app.ID == "" || app.WorkflowId != nil || core_app_workflow.IsExist("app_id", app.ID) {
			t.Fatal("blank workflow should still initialize on first load")
		}
		checkDraft(t, r, app, []string{"start"})
	}
	for _, tc := range []struct {
		template string
		slugs    []string
	}{
		{"full_conversation", []string{"start", "memory_read", "intent_recognition", "knowledge_base", "llm", "memory_write", "output_message"}},
		{"knowledge_qa", []string{"start", "knowledge_base", "llm", "output_message"}},
		{"summary", []string{"start", "llm", "output_message"}},
	} {
		t.Run(tc.template, func(t *testing.T) {
			var created core_app.CoreApp
			body := `{"mode":"workflow","name":"测试","WorkspaceId":"100000000000002","workflow_template":"` + tc.template + `"}`
			call(t, r, "POST", "", body, 201, &created)
			app := core_app.GetMulti(map[string]any{"id": created.ID, "workspace_id": workspaceID})
			if app.ID == "" || app.WorkflowId == nil || created.WorkflowId == nil || *app.WorkflowId != *created.WorkflowId {
				t.Fatal("missing workspace app or persisted workflow ID")
			}
			checkDraft(t, r, app, tc.slugs)
		})
	}
}

func checkDraft(t *testing.T, r *gin.Engine, app core_app.CoreApp, slugs []string) {
	t.Helper()
	var draft core_app_workflow.CoreAppWorkflow
	call(t, r, "GET", "/"+app.ID+"/workflows/draws", "", 200, &draft)
	if draft.ID == "" || draft.WorkspaceId != workspaceID || draft.AppId != app.ID ||
		(app.WorkflowId != nil && draft.ID != *app.WorkflowId) {
		t.Fatal("reloaded wrong draft")
	}
	graph := draft.GraphData
	if graph == nil || len(graph.Nodes) != len(slugs) {
		t.Fatalf("expected nodes %v", slugs)
	}
	// Exercise the runtime's reference resolver without calling a model or index.
	bus := map[string]any{}
	seen := map[string]bool{}
	var previousID, knowledgeID, modelID string
	var intent *intent_recognition.Node
	for i, node := range graph.Nodes {
		workflow.ResolveNodePlaceholders(node, bus)
		var meta *base.Node
		switch n := node.(type) {
		case *start.Node:
			meta = &n.Node
			for _, field := range []string{"text", "conversation_id"} {
				if _, ok := utils.GetInputValue(n.Inputs, field); !ok {
					t.Fatalf("missing start input %s", field)
				}
			}
			bus[n.ID+".text"] = "sample request"
			bus[n.ID+".conversation_id"] = "sample session"
		case *memory_read.Node:
			meta = &n.Node
			if !n.UserScoped || utils.GetInputString(n.Inputs, "source_id") != "sample session" ||
				utils.GetInputString(n.Inputs, "content") != "sample request" ||
				n.RetrievalMethod == nil || n.RetrievalMethod.SearchMethod == "" {
				t.Fatal("missing user-scoped session, query or retrieval method")
			}
			bus[n.ID+".memory_results"] = []string{"sample memory"}
		case *intent_recognition.Node:
			meta, intent = &n.Node, n
			query := utils.GetInputString(n.Inputs, "query")
			if !n.RequireMatch || n.ProviderConfig.ProviderID != "" || n.ProviderConfig.ModelID != "" ||
				!strings.Contains(query, "sample memory") || !strings.Contains(query, "sample request") {
				t.Fatal("expected a required intent match with unbound model and full context")
			}
		case *knowledge_base.Node:
			meta, knowledgeID = &n.Node, n.ID
			if n.DatabaseID != "" || !strings.Contains(utils.GetInputString(n.Inputs, "query"), "sample request") ||
				utils.FindOutput(n.Outputs, "segment_text") == nil {
				t.Fatal("bound dataset or incomplete knowledge lookup")
			}
			bus[n.ID+".segment_text"] = "sample segment"
		case *llm.Node:
			meta, modelID = &n.Node, n.ID
			if n.ProviderConfig.ProviderID != "" || n.ProviderConfig.ModelID != "" || n.SystemPrompt == "" ||
				!strings.Contains(n.UserPrompt, "sample request") ||
				(intent != nil && !strings.Contains(n.UserPrompt, "sample memory")) ||
				(knowledgeID != "" && !strings.Contains(n.UserPrompt, "sample segment")) {
				t.Fatal("bound model or missing prompt context")
			}
			bus[n.ID+".answer"] = "sample answer"
		case *memory_write.Node:
			meta = &n.Node
			content := utils.GetInputString(n.Inputs, "content")
			if !n.UserScoped || !n.EnableShortTerm || n.EnableLongTerm || n.SummaryModel.ModelID != "" || n.SummaryModel.ProviderID != "" ||
				utils.GetInputString(n.Inputs, "source_id") != "sample session" ||
				!strings.Contains(content, "sample request") || !strings.Contains(content, "sample answer") {
				t.Fatal("expected unbound short-term memory for the current conversation turn")
			}
		case *output_message.Node:
			meta = &n.Node
			if utils.GetInputString(n.Inputs, "output") != "sample answer" {
				t.Fatal("output does not reference the model answer")
			}
		default:
			t.Fatalf("unexpected node type %T", node)
		}
		if string(meta.Slug) != slugs[i] || meta.ID == "" || seen[meta.ID] {
			t.Fatalf("expected a distinct %s at index %d", slugs[i], i)
		}
		seen[meta.ID] = true
		if i > 0 && !slices.Contains(graph.Edges, workflow.Edge{FromNodeId: previousID, ToNodeId: meta.ID}) {
			t.Fatalf("missing edge to %s", meta.Slug)
		}
		previousID = meta.ID
	}
	wantEdges := len(slugs) - 1
	if intent != nil {
		wantEdges++
		targets := map[string]bool{}
		for _, item := range intent.IntentMatching {
			if strings.TrimSpace(item.Intent) != "" {
				targets[item.NodeID] = true
			}
		}
		if len(intent.IntentMatching) != 2 || !targets[knowledgeID] || !targets[modelID] ||
			!slices.Contains(graph.Edges, workflow.Edge{FromNodeId: intent.ID, ToNodeId: modelID}) {
			t.Fatal("intent must route to knowledge retrieval or directly to the model")
		}
	}
	if len(graph.Edges) != wantEdges {
		t.Fatalf("expected %d edges, got %d", wantEdges, len(graph.Edges))
	}
}

func TestCreateWorkflowFailure(t *testing.T) {
	r := setup(t)
	call(t, r, "POST", "", `{"name":"测试","mode":"workflow","workflow_template":"knowledge_search"}`, 422, nil)
	call(t, r, "POST", "", `{"name":"测试","mode":"workflow","workflow_template":"unknown"}`, 422, nil)
	call(t, r, "POST", "", `{"name":"测试","mode":"normal","workflow_template":"summary"}`, 422, nil)
	if err := database.DB.Exec(`CREATE TRIGGER reject_draft BEFORE INSERT ON core_app_workflows
		BEGIN SELECT RAISE(ABORT, 'draft rejected'); END`).Error; err != nil {
		t.Fatal(err)
	}
	call(t, r, "POST", "", `{"name":"测试","mode":"workflow","workflow_template":"summary"}`, 500, nil)
	for _, model := range []any{&core_app.CoreApp{}, &core_app_workflow.CoreAppWorkflow{}} {
		var count int64
		if err := database.DB.Model(model).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("failed creation left %d rows in %T: %v", count, model, err)
		}
	}
}
