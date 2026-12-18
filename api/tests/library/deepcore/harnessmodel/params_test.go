package harnessmodel_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/base"
)

type modelParamProbe struct {
	pb.UnimplementedInferenceServiceServer
}

func (p *modelParamProbe) HarnessRound(_ context.Context, req *pb.HarnessRoundRequest) (*pb.HarnessRoundResponse, error) {
	return &pb.HarnessRoundResponse{Done: true, Turn: &pb.HarnessTurn{Text: req.GetModel().GetModelConfigs()}}, nil
}

func (p *modelParamProbe) HarnessRoundStream(req *pb.HarnessRoundRequest, stream pb.InferenceService_HarnessRoundStreamServer) error {
	resp, _ := p.HarnessRound(stream.Context(), req)
	return stream.Send(resp)
}

func TestRoundModelParams(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	db, req := modelFixture(t, &modelParamProbe{})
	defaults := []byte(`{"max_tokens":100,"temperature":0.4,"top_p":0.8,"enable_thinking":true,"other":"keep"}`)
	if err := db.Table("core_provider_models").Where("id=?", req.ModelID).Update("configs", defaults).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		params base.ChatParams
		want   map[string]any
	}{
		// Legacy Harness used the provider's numeric defaults and disabled thinking.
		{base.ChatParams{}, map[string]any{"max_tokens": 100.0, "temperature": 0.4, "top_p": 0.8, "enable_thinking": false, "other": "keep"}},
		{base.ChatParams{Temperature: new(float32(0)), TopP: new(float32(0)), EnableThinking: false},
			map[string]any{"max_tokens": 100.0, "temperature": 0.0, "top_p": 0.0, "enable_thinking": false, "other": "keep"}},
		{base.ChatParams{MaxTokens: 128000, EnableThinking: true},
			map[string]any{"max_tokens": 128000.0, "temperature": 0.4, "top_p": 0.8, "enable_thinking": true, "other": "keep"}},
	} {
		req.ModelParams = tc.params
		for _, stream := range []bool{true, false} {
			var turn llm.Turn
			var err error
			if stream {
				turn, err = llm.GenerateStream(ctx, db, req, nil)
			} else {
				turn, err = llm.Generate(ctx, db, req)
			}
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if json.Unmarshal([]byte(turn.Text), &got) != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("wrong merged provider settings for stream=%t: %+v", stream, got)
			}
		}
	}
}
