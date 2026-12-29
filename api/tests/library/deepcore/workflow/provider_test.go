package workflow_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/models/core_provider"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	"github.com/allotroper/floqex/api/app/models/plaza_chat_conversation"
	"github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	inference "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/plaza"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	nodeutils "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
	rpc "github.com/allotroper/floqex/api/library/grpc"
	"github.com/allotroper/floqex/api/library/snowflake"
	ids "github.com/bwmarrin/snowflake"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type inferenceStub struct {
	inference.UnimplementedInferenceServiceServer
	calls chan *inference.ChatGenerateWorkerRequest
}

func (s *inferenceStub) ChatGenerateWorker(ctx context.Context, req *inference.ChatGenerateWorkerRequest) (*inference.ChatGenerateWorkerResponse, error) {
	s.calls <- req
	switch req.UserPrompt {
	case "incomplete":
		return &inference.ChatGenerateWorkerResponse{Answer: "target"}, nil
	case "fallback":
		return &inference.ChatGenerateWorkerResponse{Answer: "hello", Think: "thought", Done: true}, nil
	case "intent":
		return &inference.ChatGenerateWorkerResponse{Answer: "target", Done: true}, nil
	default:
		return &inference.ChatGenerateWorkerResponse{Answer: `{"keep":false}`, Done: true}, nil
	}
}

func (s *inferenceStub) ChatGenerateStreamWorker(req *inference.ChatGenerateWorkerRequest, stream inference.InferenceService_ChatGenerateStreamWorkerServer) error {
	s.calls <- req
	switch req.UserPrompt {
	case "fallback":
		return status.Error(codes.Unimplemented, "streaming unsupported")
	case "repeated":
		for range 2 {
			if err := stream.Send(&inference.ChatGenerateWorkerResponse{Append: "哈"}); err != nil {
				return err
			}
		}
		return stream.Send(&inference.ChatGenerateWorkerResponse{Answer: "哈哈", Done: true})
	case "final-only":
		return stream.Send(&inference.ChatGenerateWorkerResponse{Answer: "hello", Think: "thought", Done: true})
	}
	if err := stream.Send(&inference.ChatGenerateWorkerResponse{ThinkAppend: "thought", Append: "hel"}); err != nil {
		return err
	}
	switch req.UserPrompt {
	case "incomplete":
		return nil
	case "mismatch":
		return stream.Send(&inference.ChatGenerateWorkerResponse{Done: true, Answer: "hello"})
	case "trailing-error":
		if err := stream.Send(&inference.ChatGenerateWorkerResponse{Done: true, Answer: "hel"}); err != nil {
			return err
		}
		return status.Error(codes.Internal, "failed")
	case "output-limit":
		return status.Error(codes.ResourceExhausted, "model_output_limit_reached")
	case "rate-limit":
		return status.Error(codes.ResourceExhausted, "provider HTTP 429")
	case "error":
		return stream.Send(&inference.ChatGenerateWorkerResponse{Error: "upstream failed"})
	case "cancel":
		<-stream.Context().Done()
		return stream.Context().Err()
	}
	if err := stream.Send(&inference.ChatGenerateWorkerResponse{Append: "lo"}); err != nil {
		return err
	}
	return stream.Send(&inference.ChatGenerateWorkerResponse{Answer: "hello", Think: "thought", Done: true})
}

func setupInference(t *testing.T, protocol string) *inferenceStub {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	if err := db.AutoMigrate(&core_provider.CoreProvider{}, &core_provider_model.CoreProviderModel{}); err != nil {
		t.Fatal(err)
	}
	provider := core_provider.CoreProvider{
		BaseModel: models.BaseModel{ID: "1"}, WorkspaceId: "42", ProviderName: protocol, IsAvailable: true,
		SecretConfigData: map[string]any{"host": "https://gateway.invalid/v1", "secret_key": "test-only"},
	}
	if err := db.Create(&provider).Error; err != nil {
		t.Fatal(err)
	}
	model := core_provider_model.CoreProviderModel{
		BaseModel: models.BaseModel{ID: "2"}, ProviderId: provider.ID, ModelType: "llm", ModelName: "test-model", IsAvailable: true,
		ConfigsData: map[string]any{"temperature": 0.6, "top_p": 0.5, "max_tokens": 100, "enable_thinking": true},
	}
	if err := db.Create(&model).Error; err != nil {
		t.Fatal(err)
	}
	stub := &inferenceStub{calls: make(chan *inference.ChatGenerateWorkerRequest, 16)}
	server := grpc.NewServer(grpc.WaitForHandlers(true))
	inference.RegisterInferenceServiceServer(server, stub)
	listener := bufconn.Listen(1024 * 1024)
	stopped := make(chan struct{})
	go func() { defer close(stopped); _ = server.Serve(listener) }()
	t.Cleanup(func() { server.Stop(); listener.Close(); <-stopped })
	conn, err := grpc.NewClient("passthrough:///inference", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	oldDB, oldConn := database.DB, rpc.Connection
	database.DB, rpc.Connection = db, conn
	t.Cleanup(func() { conn.Close(); database.DB, rpc.Connection = oldDB, oldConn })
	return stub
}

func loadGraph(t *testing.T, raw, workspace string) *workflow.Graph {
	t.Helper()
	var graph workflow.Graph
	if err := json.Unmarshal([]byte(raw), &graph); err != nil {
		t.Fatal(err)
	}
	clone, err := graph.Clone()
	if err != nil {
		t.Fatal(err)
	}
	workflow.AssignGraphRunContext(clone, workflow.RunContext{WorkspaceID: workspace, AppID: "50", UserID: "51"})
	return clone
}

const llmGraph = `{"nodes":[{"id":"aabbccdd","slug":"llm","workspace_id":"42","provider_config":{"provider_id":"1","model_id":"2","provider_name":"stale"},"model_params":{"temperature":0,"top_p":0,"max_tokens":32,"enable_thinking":false},"system_prompt":"system","inputs":{"data":[{"name":"prompt","value":"%s"}]}}]}`

func runNode(t *testing.T, node base.WorkflowNode) (base.FinalResult, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	result := node.Run(ctx)
	var text strings.Builder
	for ev := range result.Events {
		text.WriteString(ev.Append)
	}
	return result.Final(), text.String()
}

func TestWorkflowChatProtocol(t *testing.T) {
	for _, prompt := range []string{"user", "final-only", "fallback"} {
		t.Run("thinking-"+prompt, func(t *testing.T) {
			stub := setupInference(t, "openai")
			raw := strings.Replace(fmt.Sprintf(llmGraph, prompt), `"temperature":0,"top_p":0,"max_tokens":32,"enable_thinking":false`, `"enable_thinking":true`, 1)
			graph := loadGraph(t, raw, "42")
			result, text := runNode(t, graph.Nodes[0])
			if result.Status != base.RunStatusSuccess || text != "<think>thought</think>\nhello" {
				t.Fatalf("thinking stream status=%s, error=%q, events=%q", result.Status, result.Error, text)
			}
			req := <-stub.calls
			var cfg map[string]any
			if err := json.Unmarshal([]byte(req.ModelConfigs), &cfg); err != nil {
				t.Fatal(err)
			}
			if cfg["temperature"] != 0.6 || cfg["top_p"] != 0.5 || cfg["max_tokens"] != float64(100) || cfg["enable_thinking"] != true {
				t.Fatalf("omitted parameters should keep model settings: %v", cfg)
			}
		})
	}

	for _, protocol := range []string{"openai", "openai-responses", "anthropic", "gemini"} {
		t.Run(protocol, func(t *testing.T) {
			stub := setupInference(t, protocol)
			graph := loadGraph(t, fmt.Sprintf(llmGraph, "user"), "42")
			result, text := runNode(t, graph.Nodes[0])
			answer, ok := nodeutils.GetOutputValue(nodeutils.FindOutput(result.Outputs, "answer"))
			if result.Status != base.RunStatusSuccess || !ok || answer != "hello" || text != "hello" {
				t.Fatalf("stream status=%s, error=%q, answer=%v, events=%q", result.Status, result.Error, answer, text)
			}
			req := <-stub.calls
			if req.Provider != protocol || req.Model != "test-model" || req.Host != "https://gateway.invalid/v1" || req.SecretKey != "test-only" || req.SystemPrompt != "system" || req.UserPrompt != "user" {
				t.Fatal("request did not use persisted workspace provider and legacy prompt")
			}
			var cfg map[string]any
			if err := json.Unmarshal([]byte(req.ModelConfigs), &cfg); err != nil {
				t.Fatal(err)
			}
			if cfg["temperature"] != float64(0) || cfg["top_p"] != float64(0) || cfg["max_tokens"] != float64(32) || cfg["enable_thinking"] != false {
				t.Fatalf("explicit runtime parameters lost: %v", cfg)
			}
		})
	}
}

func TestWorkflowChatScope(t *testing.T) {
	for _, tc := range []struct{ name, workspace, update string }{
		{"workspace", "43", ""},
		{"parent", "42", "UPDATE core_provider_models SET provider_id = 5"},
		{"provider-disabled", "42", "UPDATE core_providers SET is_available = false"},
		{"model-disabled", "42", "UPDATE core_provider_models SET is_available = false"},
		{"model-type", "42", "UPDATE core_provider_models SET model_type = 'text-embedding'"},
		{"missing-key", "42", `UPDATE core_providers SET secret_config = CAST('{"host":"https://gateway.invalid/v1"}' AS BLOB)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := setupInference(t, "openai")
			if tc.update != "" {
				if err := database.DB.Exec(tc.update).Error; err != nil {
					t.Fatal(err)
				}
			}
			graph := loadGraph(t, fmt.Sprintf(llmGraph, "user"), tc.workspace)
			result, text := runNode(t, graph.Nodes[0])
			if result.Status != base.RunStatusFailed || result.Error == "" || len(stub.calls) != 0 || text != "" || strings.Contains(result.Error, "test-only") {
				t.Fatal("invalid workspace/model/credential must fail before inference")
			}
		})
	}
}

func TestWorkflowChatUnary(t *testing.T) {
	const intent = `{"nodes":[{"slug":"intent_recognition","provider_config":{"provider_id":"1","model_id":"2"},"model_params":{"temperature":0,"top_p":0},"inputs":{"data":[{"name":"query","value":"%s"}]},"intent_matching":[{"intent":"match","node_id":"target"}]}]}`
	const memory = `{"nodes":[{"slug":"memory_write","summary_model":{"provider_id":"1","model_id":"2"},"summary_model_params":{"temperature":0,"top_p":0},"enable_short_term":false,"enable_long_term":true,"inputs":{"data":[{"name":"source_id","value":"10"},{"name":"content","value":"test"}]}}]}`
	stub := setupInference(t, "gemini")
	for _, raw := range []string{fmt.Sprintf(intent, "intent"), memory} {
		graph := loadGraph(t, raw, "43")
		wrong, _ := runNode(t, graph.Nodes[0])
		if wrong.Status != base.RunStatusFailed || len(stub.calls) != 0 {
			t.Fatal("cross-workspace request reached inference")
		}
		graph = loadGraph(t, raw, "42")
		result, text := runNode(t, graph.Nodes[0])
		if result.Status != base.RunStatusSuccess || len(stub.calls) != 1 {
			t.Fatalf("unary request failed: %s", result.Error)
		}
		if raw != memory && text != "target" {
			t.Fatalf("unexpected intent %q", text)
		}
		req := <-stub.calls
		var cfg map[string]any
		if err := json.Unmarshal([]byte(req.ModelConfigs), &cfg); err != nil {
			t.Fatal(err)
		}
		if req.Provider != "gemini" || cfg["temperature"] != float64(0) || cfg["top_p"] != float64(0) {
			t.Fatal("unary protocol or explicit parameters lost")
		}
	}
	graph := loadGraph(t, fmt.Sprintf(intent, "incomplete"), "42")
	result, _ := runNode(t, graph.Nodes[0])
	if result.Status != base.RunStatusFailed {
		t.Fatal("accepted incomplete unary response")
	}
}

func TestWorkflowChatCompletion(t *testing.T) {
	for _, tc := range []struct{ prompt, wantStatus, wantCode string }{
		{"user", "succeeded", ""}, {"repeated", "succeeded", ""}, {"incomplete", "failed", ""},
		{"error", "failed", ""}, {"mismatch", "failed", ""}, {"trailing-error", "failed", ""}, {"cancel", "canceled", ""},
		{"output-limit", "failed", "model_output_limit_reached"}, {"rate-limit", "failed", ""},
	} {
		t.Run(tc.prompt, func(t *testing.T) {
			stub := setupInference(t, "openai-responses")
			if err := database.DB.AutoMigrate(&plaza_chat_conversation.PlazaChatConversation{}, &plaza_chat_message.PlazaChatMessage{}); err != nil {
				t.Fatal(err)
			}
			previous := snowflake.Node
			t.Cleanup(func() { snowflake.Node = previous })
			var err error
			snowflake.Node, err = ids.NewNode(1)
			if err != nil {
				t.Fatal(err)
			}
			raw := fmt.Sprintf(llmGraph, tc.prompt)
			raw = strings.TrimSuffix(raw, "]}") + `,{"id":"ff001122","slug":"output_message","inputs":{"data":[{"name":"output","value":"{{aabbccdd.answer}}"}]}}]}`
			snapshot := json.RawMessage(`{"workflow":{"graph":` + raw + `}}`)
			release := core_app_release.CoreAppRelease{BaseModel: models.BaseModel{ID: "60"}, WorkspaceId: "42", AppId: "50", OverrideConfigs: &snapshot}
			state, err := plaza.PrepareReleasedWorkflowForStream(release, "run", plaza.ReleasedWorkflowRunParams{UserID: "51", Query: "question"})
			if err != nil {
				t.Fatal(err)
			}

			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			events := make(chan any, 20)
			done := make(chan workflow.RunResult, 1)
			go func() { done <- plaza.RunWorkflowGraph(ctx, *state.Graph, state.RunOption, events) }()
			var result workflow.RunResult
			var text, status, finalOutput string
			var nodeCode, finalCode string
			for rawEvent := range events {
				event := rawEvent.(map[string]any)
				switch event["event"] {
				case "message":
					text += event["output"].(string)
					if tc.prompt == "cancel" {
						cancel()
					}
				case "node_finished":
					data := event["data"].(map[string]any)
					if data["node_type"] == "llm" {
						nodeCode, _ = data["error_code"].(string)
					}
				case "workflow_finished":
					data := event["data"].(map[string]any)
					status = data["status"].(string)
					finalCode, _ = data["error_code"].(string)
					finalOutput, _ = data["outputs"].(map[string]any)["output"].(string)
				}
			}
			result = <-done
			if status != tc.wantStatus || (result.Err == nil) != (tc.wantStatus == "succeeded") || len(stub.calls) != 1 {
				t.Fatalf("workflow status=%q, error=%v, calls=%d", status, result.Err, len(stub.calls))
			}
			if nodeCode != tc.wantCode || finalCode != tc.wantCode {
				t.Fatalf("node code=%q, workflow code=%q, both should equal %q", nodeCode, finalCode, tc.wantCode)
			}
			if err := plaza.PersistPlazaAfterWorkflowSuccess(state.Graph, result, state.PlazaConv, release.ID, "question"); err != nil {
				t.Fatal(err)
			}
			var history []plaza_chat_message.PlazaChatMessage
			if err := database.DB.Order("id ASC").Find(&history).Error; err != nil {
				t.Fatal(err)
			}
			if tc.wantStatus == "succeeded" {
				want := "hello"
				if tc.prompt == "repeated" {
					want = "哈哈"
				}
				if text != want || finalOutput != want || len(history) != 2 || history[0].Content != "question" || history[1].Content != want {
					t.Fatalf("unexpected stream %q or history length %d", text, len(history))
				}
			} else if len(history) != 0 || workflow.AssistantOutputText(*state.Graph, result) != "" {
				t.Fatal("failed or canceled stream persisted as a successful turn")
			}
		})
	}
	t.Run("disconnected-consumer", func(t *testing.T) {
		stub := setupInference(t, "anthropic")
		graph := loadGraph(t, fmt.Sprintf(llmGraph, "cancel"), "42")
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		// The only two available slots will be filled by workflow_started and node_started.
		events := make(chan any, 2)
		done := make(chan workflow.RunResult, 1)
		go func() { done <- workflow.RunGraph(ctx, *graph, workflow.RunOption{CancelOnFirstError: true}, events) }()
		select {
		case <-stub.calls:
			cancel()
		case <-ctx.Done():
			t.Fatal("stream did not start")
		}
		select {
		case result := <-done:
			if result.Err != context.Canceled {
				t.Fatalf("expected cancellation, got %v", result.Err)
			}
		case <-time.After(3 * time.Second):
			go func() {
				for range events {
				}
			}()
			<-done
			t.Fatal("abandoned event channel blocked cancellation")
		}
	})
	t.Run("terminal-node-failure", func(t *testing.T) {
		setupInference(t, "anthropic")
		graph := loadGraph(t, fmt.Sprintf(llmGraph, "incomplete"), "42")
		events := make(chan any, 20)
		result := workflow.RunGraph(t.Context(), *graph, workflow.RunOption{CancelOnFirstError: true}, events)
		if result.Err == nil {
			t.Fatal("terminal failure was reported as success")
		}
	})
}

func TestChatGraphValidation(t *testing.T) {
	stub := setupInference(t, "gemini")
	for _, target := range []string{"aabbccdd", "missing"} {
		t.Run(target, func(t *testing.T) {
			graph := loadGraph(t, fmt.Sprintf(llmGraph, "user"), "42")
			graph.Edges = []workflow.Edge{{FromNodeId: "aabbccdd", ToNodeId: target}}
			events := make(chan any, 8)
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			res := workflow.RunGraph(ctx, *graph, workflow.RunOption{}, events)
			var status string
			for event := range events {
				e := event.(map[string]any)
				if e["event"] == "workflow_finished" {
					status = e["data"].(map[string]any)["status"].(string)
				}
			}
			if res.Err == nil || status != "failed" || ctx.Err() != nil || len(stub.calls) > 0 {
				t.Fatalf("invalid graph should fail before inference; status=%q, err=%v", status, res.Err)
			}
		})
	}
}
