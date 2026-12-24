package harnessmodel_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/provider"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/base"
	"google.golang.org/protobuf/proto"
)

type imageProbe struct {
	pb.UnimplementedInferenceServiceServer
	images []*pb.ImageInput
	t      *testing.T
	calls  atomic.Int32
}

func (p *imageProbe) check(model *pb.ChatGenerateWorkerRequest) {
	p.calls.Add(1)
	if model.GetUserPrompt() != "" || len(model.GetImages()) != len(p.images) {
		p.t.Error("unexpected text or image count in pure image RPC")
		return
	}
	for i, img := range model.GetImages() {
		if !proto.Equal(img, p.images[i]) {
			p.t.Error("lost image bytes or metadata")
		}
	}
}

func (p *imageProbe) HarnessRoundV2(_ context.Context, req *pb.HarnessRoundRequest) (*pb.HarnessRoundResponse, error) {
	p.check(req.Model)
	return &pb.HarnessRoundResponse{Done: true, Turn: &pb.HarnessTurn{Text: "ok"}}, nil
}

func (p *imageProbe) HarnessRoundStreamV2(req *pb.HarnessRoundRequest, stream pb.InferenceService_HarnessRoundStreamV2Server) error {
	out, _ := p.HarnessRoundV2(stream.Context(), req)
	return stream.Send(out)
}

func (p *imageProbe) ChatGenerateWorkerV2(_ context.Context, req *pb.ChatGenerateWorkerRequest) (*pb.ChatGenerateWorkerResponse, error) {
	p.check(req)
	return &pb.ChatGenerateWorkerResponse{Done: true, Answer: "ok"}, nil
}

func (p *imageProbe) ChatGenerateStreamWorkerV2(req *pb.ChatGenerateWorkerRequest, stream pb.InferenceService_ChatGenerateStreamWorkerV2Server) error {
	out, _ := p.ChatGenerateWorkerV2(stream.Context(), req)
	return stream.Send(out)
}

func TestVisionDispatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	probe := &imageProbe{t: t, images: []*pb.ImageInput{
		{MimeType: "image/png", Data: []byte("private-image-a"), Source: "turn", Ordinal: 1},
		{MimeType: "image/webp", Data: []byte("private-image-b"), Source: "history:7", Ordinal: 2},
	}}
	db, q := modelFixture(t, probe)
	q.Query, q.Images = "", probe.images
	raw, err := json.Marshal(q)
	if err != nil || bytes.Contains(raw, []byte("history:7")) || bytes.Contains(raw, []byte(base64.StdEncoding.EncodeToString(q.Images[0].Data))) {
		t.Fatal("model request leaked transient images into JSON")
	}
	if _, err := llm.Generate(ctx, db, q); !errors.Is(err, provider.ErrVisionDisabled) {
		t.Fatal("missing capability accepted")
	}
	if err := db.Table("core_provider_models").Where("id=?", q.ModelID).Update("configs", []byte(`{"supports_vision":true}`)).Error; err != nil {
		t.Fatal(err)
	}
	out, err := llm.Generate(ctx, db, q)
	if err != nil || out.Text != "ok" {
		t.Fatalf("agent unary: %v", err)
	}
	out, err = llm.GenerateStream(ctx, db, q, nil)
	if err != nil || out.Text != "ok" {
		t.Fatalf("agent stream: %v", err)
	}
	m, err := provider.NewChatRequestDB(ctx, db, q.WorkspaceID, q.ProviderID, q.ModelID, base.ChatParams{})
	if err != nil {
		t.Fatal(err)
	}
	m.Images = q.Images
	res, err := provider.GenerateChat(ctx, m)
	if err != nil || res.GetAnswer() != "ok" {
		t.Fatalf("chat unary: %v", err)
	}
	if err := provider.StreamChat(ctx, m, func(res *pb.ChatGenerateWorkerResponse) error {
		if !res.Done || res.Answer != "ok" {
			t.Error("missing final frame")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Table("core_provider_models").Where("id=?", q.ModelID).Update("configs", []byte(`{"supports_vision":false}`)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := llm.GenerateStream(ctx, db, q, nil); !errors.Is(err, provider.ErrVisionDisabled) || probe.calls.Load() != 4 {
		t.Fatal("stale capability used or incorrect number of model calls")
	}
}

func TestVisionRejectsLegacyAndOverBudget(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	legacy := &stub{t: t}
	db, q := modelFixture(t, legacy)
	if err := db.Table("core_provider_models").Where("id=?", q.ModelID).Update("configs", []byte(`{"max_tokens":100,"supports_vision":true}`)).Error; err != nil {
		t.Fatal(err)
	}
	q.Images = []*pb.ImageInput{{MimeType: "image/jpeg", Data: []byte("image"), Source: "turn", Ordinal: 1}}
	_, unary := llm.Generate(ctx, db, q)
	_, stream := llm.GenerateStream(ctx, db, q, nil)
	m, err := provider.NewChatRequestDB(ctx, db, q.WorkspaceID, q.ProviderID, q.ModelID, base.ChatParams{})
	if err != nil {
		t.Fatal(err)
	}
	m.Images = q.Images
	_, chat := provider.GenerateChat(ctx, m)
	chatStream := provider.StreamChat(ctx, m, func(*pb.ChatGenerateWorkerResponse) error { return nil })
	for _, err := range []error{unary, stream, chat, chatStream} {
		if !errors.Is(err, provider.ErrVisionRPC) {
			t.Fatalf("expected upgrade notice, got %v", err)
		}
	}
	if legacy.calls.Load() != 0 {
		t.Fatal("retried without images")
	}
	large := &pb.ImageInput{MimeType: "image/png", Data: make([]byte, 4<<20), Source: "turn", Ordinal: 1}
	q.Images = []*pb.ImageInput{large, large, large}
	q.History = []llm.Turn{{Text: strings.Repeat("x", 8<<20)}}
	if _, err := llm.Generate(ctx, db, q); !errors.Is(err, provider.ErrVisionLimit) {
		t.Fatalf("full RPC with history must fit 20 MiB: %v", err)
	}
	q.History = nil
	q.Images = append(q.Images, m.Images[0])
	if _, err := llm.Generate(ctx, db, q); !errors.Is(err, provider.ErrVisionLimit) {
		t.Fatal("aggregate image limit not enforced")
	}
	q.Images = []*pb.ImageInput{{MimeType: "image/png", Data: make([]byte, 5<<20+1), Source: "turn", Ordinal: 1}}
	if _, err := llm.Generate(ctx, db, q); !errors.Is(err, provider.ErrVisionLimit) {
		t.Fatal("single image limit not enforced")
	}
}
