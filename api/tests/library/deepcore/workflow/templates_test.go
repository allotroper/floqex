package workflow_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_app_memory_config"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/app/models/core_memory_library"
	"github.com/allotroper/floqex/api/app/models/core_memory_segment"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	datasetpb "github.com/allotroper/floqex/api/app/rpc/pb/client/dataset"
	"github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/intent_recognition"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/knowledge_base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/memory_write"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/output_message"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/start"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
	rpc "github.com/allotroper/floqex/api/library/grpc"
	"github.com/allotroper/floqex/api/library/snowflake"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// 复用模型测试的内存数据库和流式推理服务，单次 RPC 按场景返回。
func setupTemplateRPC(t *testing.T, unary func(req, resp any) error) *inferenceStub {
	t.Helper()
	stub := setupInference(t, "openai")
	wrapWorkflowUnary(t, unary)
	if err := database.DB.AutoMigrate(&core_dataset.CoreDataset{}); err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Create(&core_dataset.CoreDataset{
		BaseModel: models.BaseModel{ID: "63"}, WorkspaceId: "42", Model: new("test-model"),
		RetrievalMethod: new(json.RawMessage(`{"search_method":"semantic_search"}`)),
	}).Error; err != nil {
		t.Fatal(err)
	}
	return stub
}

func wrapWorkflowUnary(t *testing.T, unary func(req, resp any) error) {
	t.Helper()
	old := rpc.Connection
	conn, err := grpc.NewClient("passthrough:///workflow", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithUnaryInterceptor(func(_ context.Context, _ string, req, resp any, _ *grpc.ClientConn, _ grpc.UnaryInvoker, _ ...grpc.CallOption) error {
			return unary(req, resp)
		}),
		grpc.WithStreamInterceptor(func(ctx context.Context, desc *grpc.StreamDesc, _ *grpc.ClientConn, method string, _ grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
			return old.NewStream(ctx, desc, method, opts...)
		}))
	if err != nil {
		t.Fatal(err)
	}
	rpc.Connection = conn
	t.Cleanup(func() { conn.Close(); rpc.Connection = old })
}

func runTemplate(t *testing.T, graph *workflow.Graph, rc workflow.RunContext, text, conversation string) workflow.RunResult {
	t.Helper()
	g, err := graph.Clone()
	if err != nil {
		t.Fatal(err)
	}
	workflow.AssignGraphRunContext(g, rc)
	inputs := workflow.UpsertInput(nil, "text", text)
	workflow.AssignStartNodeInputs(g, workflow.UpsertInput(inputs, "conversation_id", conversation))
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	events := make(chan any, 32)
	res := workflow.RunGraph(ctx, *g, workflow.RunOption{CancelOnFirstError: true}, events)
	var streamed string
	for raw := range events {
		if e := raw.(map[string]any); e["event"] == "message" {
			streamed += e["output"].(string)
		}
	}
	if want := workflow.AssistantOutputText(*g, res); streamed != want {
		t.Errorf("expected stream %q, got %q", want, streamed)
	}
	return res
}

func TestKnowledgeNodeOutputs(t *testing.T) {
	const hits = `[{"page_content":"乙","meta_data":{"score":0.2}},{"page_content":"甲","meta_data":{"score":0.9}}]`
	for _, tc := range []struct {
		name, workspace, results, want, wantErr string
		wantCalls                               int
	}{
		{"hits", "42", hits, "甲\n\n---\n\n乙", "", 1},
		{"empty", "42", "[]", "未检索到相关内容，请尝试更换关键词。", "", 1},
		{"legacy", "42", hits, "[甲 乙]", "", 1},
		{"other-workspace", "43", hits, "", "知识库不存在", 0},
		{"invalid-response", "42", "{", "", "检索结果格式错误", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			setupTemplateRPC(t, func(req, resp any) error {
				calls++
				if got := req.(*datasetpb.SearchSegmentsRequest).Query; got != "测试问题" {
					t.Errorf("unexpected query %q", got)
				}
				resp.(*datasetpb.SearchSegmentsResponse).Results = tc.results
				return nil
			})
			begin, kb, out := start.Create(), knowledge_base.Create(), output_message.Create()
			begin.ID, kb.ID, out.ID = "11111111", "22222222", "33333333"
			kb.DatabaseID = "63"
			kb.RetrievalMethod = &knowledge.RetrievalMethod{SearchMethod: "semantic_search", TopK: 3}
			kb.Inputs = workflow.UpsertInput(kb.Inputs, "query", "{{"+begin.ID+".text}}")
			field := "segment_text"
			if tc.name == "legacy" {
				field = "segment_results"
				kb.Outputs.Data = []base.Output{{Name: field, Type: "array"}}
			}
			out.Inputs = workflow.UpsertInput(out.Inputs, "output", "{{"+kb.ID+"."+field+"}}")
			graph := &workflow.Graph{Nodes: []base.WorkflowNode{begin, kb, out}}
			res := runTemplate(t, graph, workflow.RunContext{WorkspaceID: tc.workspace}, "测试问题", "71")
			if calls != tc.wantCalls {
				t.Fatalf("expected %d search requests, got %d", tc.wantCalls, calls)
			}
			if tc.wantErr != "" {
				if res.Err == nil || !strings.Contains(res.Err.Error(), tc.wantErr) {
					t.Fatalf("expected %q, got %v", tc.wantErr, res.Err)
				}
				return
			}
			if got := workflow.AssistantOutputText(*graph, res); res.Err != nil || got != tc.want {
				t.Fatalf("output %q, error %v", got, res.Err)
			}
			if tc.results == hits {
				value, _ := utils.GetOutputValue(utils.FindOutput(res.ByNode[kb.ID].Outputs, "segment_results"))
				if texts, ok := value.([]string); !ok || !slices.Equal(texts, []string{"甲", "乙"}) {
					t.Fatalf("unexpected segment_results: %#v", value)
				}
			}
		})
	}
}

func TestFullConversationTemplate(t *testing.T) {
	graph, ok := workflow.NewTemplateGraph("full_conversation")
	if !ok {
		t.Fatal("missing full_conversation template")
	}
	var kbID, llmID string
	for _, node := range graph.Nodes {
		switch n := node.(type) {
		case *knowledge_base.Node:
			kbID, n.DatabaseID = n.ID, "63"
			n.RetrievalMethod = &knowledge.RetrievalMethod{SearchMethod: "semantic_search", TopK: 3}
		case *intent_recognition.Node:
			n.ProviderConfig = intent_recognition.ProviderConfig{ProviderID: "1", ModelID: "2"}
		case *llm.Node:
			llmID = n.ID
			n.ProviderConfig = llm.ProviderConfig{ProviderID: "1", ModelID: "2"}
		case *memory_write.Node:
			n.SummaryModel = memory_write.SummaryModelConfig{ProviderID: "1", ModelID: "2"}
		}
	}

	// 检索替身只返回本集合最近一次真实写入的摘要。
	memory := map[string]string{}
	var target, query, previous string
	hasContext := func(prompt string) bool {
		return strings.Contains(prompt, query) && strings.Contains(prompt, previous) &&
			strings.Contains(prompt, "摘要-") == (previous != "")
	}
	var searches, reads, writes int
	stub := setupTemplateRPC(t, func(req, resp any) error {
		switch r := req.(type) {
		case *inference.ChatGenerateWorkerRequest:
			reply := resp.(*inference.ChatGenerateWorkerResponse)
			reply.Done = true
			if strings.Contains(r.SystemPrompt, kbID) && strings.Contains(r.SystemPrompt, llmID) {
				if !hasContext(r.UserPrompt) {
					return fmt.Errorf("missing or unexpected context in intent prompt")
				}
				reply.Answer = target
			} else {
				if !strings.Contains(r.UserPrompt, query) || !strings.Contains(r.UserPrompt, "hello") {
					return fmt.Errorf("memory lacks current question or reply")
				}
				reply.Answer = "摘要-" + query
			}
		case *datasetpb.SearchSegmentsRequest:
			if r.Query != query {
				return fmt.Errorf("unexpected retrieval query %q", r.Query)
			}
			var ds store.Dataset
			if err := json.Unmarshal([]byte(r.Dataset), &ds); err != nil {
				return err
			}
			text := "知识命中"
			if ds.ID == "63" {
				searches++
				if query == "失败" {
					return fmt.Errorf("search unavailable")
				}
			} else {
				reads++
				text = memory[ds.Collection.Name]
			}
			resp.(*datasetpb.SearchSegmentsResponse).Results = fmt.Sprintf(`[{"page_content":%q}]`, text)
		case *datasetpb.WriteSegmentRequest:
			var ds store.Dataset
			if err := json.Unmarshal([]byte(r.Dataset), &ds); err != nil {
				return err
			}
			writes++
			memory[ds.Collection.Name] = r.Content
			reply := resp.(*datasetpb.WriteSegmentResponse)
			reply.IndexNodeId, reply.IndexNodeHash = snowflake.GetStringID(), "test-hash"
		default:
			return fmt.Errorf("unexpected RPC %T", req)
		}
		return nil
	})
	oldNode := snowflake.Node
	t.Cleanup(func() { snowflake.Node = oldNode })
	snowflake.InitSnowflakeNode()
	db := database.DB
	if err := db.AutoMigrate(&core_app_memory_config.CoreAppMemoryConfig{}, &core_memory_library.CoreMemoryLibrary{}, &core_memory_segment.CoreMemorySegment{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&core_provider_model.CoreProviderModel{
		BaseModel: models.BaseModel{ID: "3"}, ProviderId: "1", ModelType: "text-embedding",
		ModelName: "test-embedding", IsAvailable: true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&core_app_memory_config.CoreAppMemoryConfig{
		WorkspaceId: "42", AppId: "50", EmbeddingProviderId: "1", EmbeddingProviderModelId: "3",
	}).Error; err != nil {
		t.Fatal(err)
	}

	for _, turn := range []struct {
		user, conversation, text, route, previous, wantErr string
	}{
		{"51", "71", "出差报销需要哪些材料", kbID, "", ""},
		{"51", "71", "发票有什么要求", kbID, "摘要-出差报销需要哪些材料", ""},
		{"51", "71", "把刚才的回答整理成清单", llmID, "摘要-发票有什么要求", ""},
		{"51", "71", "多谢", llmID, "摘要-把刚才的回答整理成清单", ""},
		{"52", "71", "新用户", llmID, "", ""},
		{"51", "72", "新会话", llmID, "", ""},
		{"51", "71", "失败", kbID, "摘要-多谢", "search unavailable"},
		{"51", "71", "未知意图", "unmapped", "摘要-多谢", "意图识别未返回有效的目标节点"},
		{"51", "71", "空意图", "", "摘要-多谢", "意图识别未返回有效的目标节点"},
		{"", "71", "未登录", "", "", "会话记忆缺少运行用户"},
	} {
		target, query, previous = turn.route, turn.text, turn.previous
		searches, reads, writes = 0, 0, 0
		rc := workflow.RunContext{WorkspaceID: "42", AppID: "50", UserID: turn.user}
		res := runTemplate(t, graph, rc, query, turn.conversation)
		if searches > 1 || reads > 1 || (searches == 1) != (target == kbID) || (reads == 1) != (previous != "") {
			t.Fatalf("%s: unexpected knowledge searches=%d, memory reads=%d, error=%v", query, searches, reads, res.Err)
		}
		if turn.wantErr != "" {
			if res.Err == nil || !strings.Contains(res.Err.Error(), turn.wantErr) || writes != 0 || len(stub.calls) != 0 {
				t.Fatalf("%s should fail before answering or writing memory, got %v", query, res.Err)
			}
			continue
		}
		if res.Err != nil || writes != 1 || len(stub.calls) != 1 || workflow.AssistantOutputText(*graph, res) != "hello" {
			t.Fatalf("%s: expected one answer and one write, got %d and %d, error=%v", query, len(stub.calls), writes, res.Err)
		}
		prompt := (<-stub.calls).UserPrompt
		if !hasContext(prompt) || strings.Contains(prompt, "知识命中") != (target == kbID) {
			t.Fatalf("%s: unexpected context in reply prompt %q", query, prompt)
		}
	}
	var count int64
	if err := db.Model(&core_memory_segment.CoreMemorySegment{}).Count(&count).Error; err != nil || count != 6 {
		t.Fatalf("expected six persisted turns, got %d, error=%v", count, err)
	}
}
