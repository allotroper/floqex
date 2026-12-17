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
	model := req.GetModel()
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
	t, err := chat.GenerateRound(ctx, model.GetProvider(), chatInput(model), tools, history)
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
