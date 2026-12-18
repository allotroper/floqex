package harnessmodel_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_provider"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	rpc "github.com/allotroper/floqex/api/library/grpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type stub struct {
	pb.UnimplementedInferenceServiceServer
	calls atomic.Int32
	t     *testing.T
}

func (s *stub) HarnessRound(ctx context.Context, req *pb.HarnessRoundRequest) (*pb.HarnessRoundResponse, error) {
	s.calls.Add(1)
	m := req.GetModel()
	if m.GetHost() != "https://provider.invalid" || m.GetSecretKey() != "test-only" || m.GetProvider() != "gemini" ||
		m.GetModel() != "fixture" || m.GetSystemPrompt() != "rules" || !strings.Contains(m.GetModelConfigs(), `"max_tokens":100`) {
		s.t.Error("incorrect workspace credential resolution or settings")
	}
	out := &pb.HarnessRoundResponse{Turn: &pb.HarnessTurn{Text: "complete"}, Done: true}
	switch m.UserPrompt {
	case "question":
		if len(req.History) == 0 {
			if len(req.Tools) != 1 || req.Tools[0].Name != "delegate" || string(req.Tools[0].Schema) != `{"type":"object"}` {
				s.t.Error("tool declarations were not forwarded")
			}
			out.Turn = &pb.HarnessTurn{Calls: []*pb.HarnessCall{
				{Id: "first", Name: "delegate", Arguments: []byte(`{"task":"a"}`), Signature: "opaque"},
				{Id: "second", Name: "delegate", Arguments: []byte(`{"task":"b"}`)},
			}}
		} else {
			h := req.History[0]
			if len(req.Tools) != 0 || len(h.Calls) != 2 || h.Calls[0].Name != "delegate" {
				s.t.Error("historical delegation must survive without restoring the capability")
			}
			if len(h.Calls) != 2 || h.Calls[0].Signature != "opaque" || h.Calls[1].Id != "second" || len(h.Results) != 2 || h.Results[0] != "one" || h.Results[1] != "two" {
				s.t.Error("missing or misordered history")
			}
		}
	case "partial":
		out.Done = false
	case "unknown":
		out.Turn.Calls = []*pb.HarnessCall{{Id: "a", Name: "write", Arguments: []byte("{}")}}
	case "bad-args":
		out.Turn.Calls = []*pb.HarnessCall{{Id: "a", Name: "example_tool", Arguments: []byte("[]")}}
	case "already-used":
		out.Turn.Calls = []*pb.HarnessCall{{Id: "second", Name: "example_tool", Arguments: []byte("{}")}}
	case "old-service":
		return nil, status.Error(codes.Unimplemented, "private detail")
	}
	return out, nil
}

func modelFixture(t *testing.T, fake pb.InferenceServiceServer) (*gorm.DB, llm.Request) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&core_provider.CoreProvider{}, &core_provider_model.CoreProviderModel{}); err != nil {
		t.Fatal(err)
	}
	provider := core_provider.CoreProvider{BaseModel: models.BaseModel{ID: "1"}, WorkspaceId: "42", ProviderName: "gemini", IsAvailable: true,
		SecretConfigData: map[string]any{"host": "https://provider.invalid/", "secret_key": "test-only"}}
	model := core_provider_model.CoreProviderModel{BaseModel: models.BaseModel{ID: "2"}, ProviderId: "1", ModelType: "llm", ModelName: "fixture", IsAvailable: true, ConfigsData: map[string]any{"max_tokens": 100}}
	if err := db.Create(&provider).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model).Error; err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer(grpc.WaitForHandlers(true))
	pb.RegisterInferenceServiceServer(server, fake)
	listener := bufconn.Listen(1 << 20)
	done := make(chan struct{})
	go func() { defer close(done); _ = server.Serve(listener) }()
	t.Cleanup(func() { server.Stop(); listener.Close(); <-done })
	conn, err := grpc.NewClient("passthrough:///harness", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	old := rpc.Connection
	rpc.Connection = conn
	t.Cleanup(func() { rpc.Connection = old; conn.Close() })
	q := llm.Request{WorkspaceID: "42", ProviderID: "1", ModelID: "2", System: "rules", Query: "question", Tools: []llm.Tool{{Name: "delegate", Description: "delegate", Schema: json.RawMessage(`{"type":"object"}`)}}}
	return db, q
}

func TestHarnessModelGenerate(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	fake := &stub{t: t}
	db, q := modelFixture(t, fake)
	first, err := llm.Generate(ctx, db, q)
	if err != nil || len(first.Calls) != 2 || first.Text != "" {
		t.Fatalf("tool round failed: %v", err)
	}
	q.History = []llm.Turn{first}
	if _, err = llm.Generate(ctx, db, q); !errors.Is(err, llm.ErrInvalid) {
		t.Fatal("unpaired calls accepted")
	}
	q.History[0].Results = []string{"one", ""}
	if _, err = llm.Generate(ctx, db, q); !errors.Is(err, llm.ErrInvalid) {
		t.Fatal("pending result slot accepted")
	}
	q.History[0].Results = []string{"one", "two"}
	// After the last child slot has been used the parent can still consume
	// completed child results and produce an answer.
	resume := q
	resume.Tools = nil
	final, err := llm.Generate(ctx, db, resume)
	if err != nil || final.Text != "complete" || fake.calls.Load() != 2 {
		t.Fatalf("incomplete history: %v", err)
	}
	for _, query := range []string{"partial", "unknown", "bad-args", "already-used", "old-service"} {
		bad := q
		bad.Tools = []llm.Tool{{Name: "example_tool", Schema: json.RawMessage(`{"type":"object"}`)}}
		bad.Query = query
		got, err := llm.Generate(ctx, db, bad)
		if err == nil || got.Text != "" || len(got.Calls) > 0 || strings.Contains(err.Error(), "private detail") {
			t.Errorf("bad response accepted: %s", query)
		}
	}
	count := fake.calls.Load()
	for _, change := range []func(*llm.Request){
		func(r *llm.Request) { r.WorkspaceID = "99" },
		func(r *llm.Request) { r.ProviderID = "99" },
		func(r *llm.Request) { r.ModelID = "99" },
		func(r *llm.Request) { r.Tools = append(r.Tools, r.Tools[0]) },
	} {
		bad := q
		change(&bad)
		if _, err = llm.Generate(ctx, db, bad); err == nil {
			t.Fatal("bad provider scope or tools accepted")
		}
	}
	if err := db.Table("core_provider_models").Where("id = ?", "2").Update("is_available", false).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = llm.Generate(ctx, db, q); err == nil || fake.calls.Load() != count {
		t.Fatal("unauthorized generation reached model")
	}
	cancel()
	if _, err = llm.Generate(ctx, db, q); !errors.Is(err, context.Canceled) {
		t.Fatalf("lost cancellation: %v", err)
	}
}
