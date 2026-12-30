package provider_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/define"
	"github.com/allotroper/floqex/api/app/models/core_provider"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	dataset "github.com/allotroper/floqex/api/app/rpc/pb/client/dataset"
	inference "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	rpc "github.com/allotroper/floqex/api/library/grpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

type connectionStub struct {
	inference.UnimplementedInferenceServiceServer
	calls    chan *inference.ChatGenerateWorkerRequest
	canceled chan struct{}
}

func (s *connectionStub) ChatGenerateWorker(ctx context.Context, req *inference.ChatGenerateWorkerRequest) (*inference.ChatGenerateWorkerResponse, error) {
	s.calls <- req
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 31*time.Second {
		return nil, status.Error(codes.Internal, "missing deadline")
	}
	switch req.Model {
	case "wait":
		<-ctx.Done()
		close(s.canceled)
		return nil, ctx.Err()
	case "sample":
		return &inference.ChatGenerateWorkerResponse{Answer: "fixture-key", Done: true}, nil
	case "empty":
		return &inference.ChatGenerateWorkerResponse{Answer: " ", Think: "fixture-key", Done: true}, nil
	case "incomplete":
		return &inference.ChatGenerateWorkerResponse{Answer: "fixture-key"}, nil
	case "failed":
		return &inference.ChatGenerateWorkerResponse{Done: true, Error: "fixture-key"}, nil
	}
	code := map[string]codes.Code{
		"denied":  codes.PermissionDenied,
		"unknown": codes.NotFound,
		"limited": codes.ResourceExhausted,
		"timeout": codes.DeadlineExceeded,
		"down":    codes.Unavailable,
		"params":  codes.InvalidArgument,
	}
	return nil, status.Error(code[req.Model], "fixture-key")
}

func setupRPC(t *testing.T, retrieval ...dataset.DatasetServiceServer) *connectionStub {
	t.Helper()
	stub := &connectionStub{calls: make(chan *inference.ChatGenerateWorkerRequest, 32), canceled: make(chan struct{})}
	server := grpc.NewServer(grpc.WaitForHandlers(true))
	inference.RegisterInferenceServiceServer(server, stub)
	for _, service := range retrieval {
		dataset.RegisterDatasetServiceServer(server, service)
	}
	listener := bufconn.Listen(1024 * 1024)
	stopped := make(chan struct{})
	go func() { defer close(stopped); _ = server.Serve(listener) }()
	t.Cleanup(func() { server.Stop(); listener.Close(); <-stopped })
	client, err := grpc.NewClient("passthrough:///inference", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	old := rpc.Connection
	rpc.Connection = client
	t.Cleanup(func() { client.Close(); rpc.Connection = old })
	return stub
}

func TestProviderConnection(t *testing.T) {
	r := setup(t)
	stub := setupRPC(t)
	var p core_provider.CoreProvider
	for _, protocol := range []string{"gemini", "anthropic", "openai-responses", "dashscope", "openai"} {
		call(t, r, "POST", providers, payload(protocol, host, "fixture-key", `,"models":[`+llm+`]`), 201, &p)
		path := providers + "/" + p.ID + "/models/" + p.Models[0].ID + "/test"
		var result map[string]int64
		call(t, r, "POST", path, `{"settings":{"host":"https://other.invalid"},"model":"ignored","prompt":"ignored"}`, 200, &result)
		if latency, ok := result["latency_ms"]; !ok || latency < 0 || len(result) != 1 {
			t.Fatal("test returned more than latency or missing latency")
		}
		if len(stub.calls) != 1 {
			t.Fatal("expected one inference call")
		}
		req := <-stub.calls
		var cfg map[string]any
		if err := json.Unmarshal([]byte(req.ModelConfigs), &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg["max_tokens"] != float64(512) || req.UserPrompt != "Reply with OK." || req.SecretKey != "fixture-key" || req.Host != host || req.Model != "sample" || req.Provider != protocol {
			t.Fatal("probe did not use stored model and fixed prompt")
		}
	}
	path := providers + "/" + p.ID
	modelPath := path + "/models/" + p.Models[0].ID
	for _, tc := range []struct{ model, expected string }{
		{"denied", "401/403"}, {"unknown", "404"}, {"limited", "429"}, {"timeout", "超时"},
		{"down", "无法连接"}, {"params", "参数"}, {"empty", "有效文本"}, {"incomplete", "测试失败"}, {"failed", "测试失败"},
	} {
		call(t, r, "PUT", modelPath, fmt.Sprintf(`{"model":{"model_name":%q,"model_type":"llm"}}`, tc.model), 200, nil)
		msg := call(t, r, "POST", modelPath+"/test", "", 422, nil)
		if !strings.Contains(msg, tc.expected) || len(stub.calls) != 1 {
			t.Fatalf("missing diagnostic for %s", tc.model)
		}
		<-stub.calls
	}
	call(t, r, "PUT", modelPath, `{"model":{"model_name":"wait","model_type":"llm"}}`, 200, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(ctx, "POST", modelPath+"/test", nil)
	done := make(chan struct{})
	go func() { defer close(done); r.ServeHTTP(rec, req) }()
	select {
	case <-stub.calls:
		cancel()
	case <-ctx.Done():
		<-done
		t.Fatal("test did not reach RPC")
	}
	<-done
	select {
	case <-stub.canceled:
	case <-time.After(3 * time.Second):
		t.Fatal("HTTP cancel did not reach inference")
	}
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "取消") {
		t.Fatal("canceled probe reported successful generation")
	}

	call(t, r, "PUT", modelPath, `{"model":`+llm+`}`, 200, nil)
	call(t, r, "POST", otherProviders+"/"+p.ID+"/models/"+p.Models[0].ID+"/test", `{"WorkspaceId":"`+p.WorkspaceId+`"}`, 422, nil)
	var second core_provider.CoreProvider
	call(t, r, "POST", providers, payload("gemini", host, "fixture-key", ""), 201, &second)
	call(t, r, "POST", providers+"/"+second.ID+"/models/"+p.Models[0].ID+"/test", "", 422, nil)
	var vector core_provider_model.CoreProviderModel
	call(t, r, "POST", path+"/models", `{"model":`+embedding+`}`, 201, &vector)
	call(t, r, "POST", path+"/models/"+vector.ID+"/test", "", 422, nil)
	call(t, r, "PUT", modelPath, `{"model":`+llm+`,"is_available":false}`, 200, nil)
	call(t, r, "POST", modelPath+"/test", "", 422, nil)
	call(t, r, "PUT", modelPath, `{"model":`+llm+`,"is_available":true}`, 200, nil)
	call(t, r, "PUT", path, payload("openai", host, define.DisplayHidden, `,"is_available":false`), 200, nil)
	call(t, r, "POST", modelPath+"/test", "", 422, nil)
	if len(stub.calls) != 0 {
		t.Fatal("ineligible model reached inference")
	}
}
