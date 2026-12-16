package app_test

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	controller "github.com/allotroper/floqex/api/app/http/controllers/api/v1/app"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_workflow"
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
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const workspaceID = "100000000000001"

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
	if err := db.AutoMigrate(&core_app.CoreApp{}, &core_app_workflow.CoreAppWorkflow{}); err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	apps := r.Group("/v1/workspace/:workspace_id/apps", func(c *gin.Context) {
		c.Set("current_user", user.User{BaseModel: models.BaseModel{ID: "200000000000001"}})
	})
	apps.POST("", new(controller.AppController).Store)
	apps.GET("/:app_id/workflows/draws", new(controller.WorkflowController).Show)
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
