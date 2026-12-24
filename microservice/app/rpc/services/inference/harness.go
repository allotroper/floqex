package inference

import (
	"context"
	"errors"

	pb "github.com/allotroper/floqex/microservice/app/rpc/pb/server/inference"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/chat"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (p *Service) HarnessRound(ctx context.Context, req *pb.HarnessRoundRequest) (*pb.HarnessRoundResponse, error) {
	return harnessRound(ctx, req, false, nil, nil)
}

func (p *Service) HarnessRoundV2(ctx context.Context, req *pb.HarnessRoundRequest) (*pb.HarnessRoundResponse, error) {
	return harnessRound(ctx, req, true, nil, nil)
}

func (p *Service) HarnessRoundStream(req *pb.HarnessRoundRequest, stream pb.InferenceService_HarnessRoundStreamServer) error {
	return harnessRoundStream(req, stream, false)
}

func (p *Service) HarnessRoundStreamV2(req *pb.HarnessRoundRequest, stream pb.InferenceService_HarnessRoundStreamV2Server) error {
	return harnessRoundStream(req, stream, true)
}

func harnessRoundStream(req *pb.HarnessRoundRequest, stream pb.InferenceService_HarnessRoundStreamServer, vision bool) error {
	// Old workers treat an unknown delta as an invalid empty frame. This
	// capability flag never changes what we ask the model to generate.
	var onThinking func(string) error
	if req.GetIncludeThinking() {
		onThinking = func(text string) error {
			return stream.Send(&pb.HarnessRoundResponse{ThinkingDelta: text})
		}
	}
	final, err := harnessRound(stream.Context(), req, vision, func(text string) error {
		return stream.Send(&pb.HarnessRoundResponse{TextDelta: text})
	}, onThinking)
	if err != nil {
		return err
	}
	return stream.Send(final)
}

func harnessRound(ctx context.Context, req *pb.HarnessRoundRequest, vision bool, onText, onThinking func(string) error) (*pb.HarnessRoundResponse, error) {
	model := req.GetModel()
	if err := validateVersion(model, vision); err != nil {
		return nil, err
	}
	var tools []chat.Tool
	for _, t := range req.GetTools() {
		tools = append(tools, chat.Tool{Name: t.GetName(), Description: t.GetDescription(), Schema: t.GetSchema()})
	}
	var history []chat.Turn
	for _, h := range req.GetHistory() {
		t := chat.Turn{Text: h.GetText(), Results: h.GetResults(), EncryptedReasoning: h.GetEncryptedReasoning()}
		for _, c := range h.GetCalls() {
			t.Calls = append(t.Calls, chat.Call{ID: c.GetId(), Name: c.GetName(), Arguments: c.GetArguments(), Signature: c.GetSignature()})
		}
		history = append(history, t)
	}
	t, err := chat.GenerateRoundWithPreviews(ctx, model.GetProvider(), chatInput(model), tools, history, onText, onThinking)
	if errors.Is(err, chat.ErrRoundInput) {
		return nil, status.Error(codes.InvalidArgument, "invalid harness request")
	}
	if err != nil {
		return nil, chatError(err)
	}
	out := &pb.HarnessTurn{Text: t.Text, EncryptedReasoning: t.EncryptedReasoning}
	for _, c := range t.Calls {
		out.Calls = append(out.Calls, &pb.HarnessCall{Id: c.ID, Name: c.Name, Arguments: c.Arguments, Signature: c.Signature})
	}
	return &pb.HarnessRoundResponse{Turn: out, Done: true}, nil
}
