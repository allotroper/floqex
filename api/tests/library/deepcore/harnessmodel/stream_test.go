package harnessmodel_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type streamStub struct {
	*stub
	send func(*pb.HarnessRoundRequest, pb.InferenceService_HarnessRoundStreamServer) error
}

func (s *streamStub) HarnessRoundStream(req *pb.HarnessRoundRequest, stream pb.InferenceService_HarnessRoundStreamServer) error {
	return s.send(req, stream)
}

func TestHarnessModelGenerateStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	first := make(chan struct{})
	fake := &streamStub{stub: &stub{t: t}}
	fake.send = func(req *pb.HarnessRoundRequest, stream pb.InferenceService_HarnessRoundStreamServer) error {
		if req.IncludeThinking {
			t.Error("text-only client opted into thinking frames")
		}
		// Legacy callers ignore unsolicited progress without mixing it into text.
		if req.Model.UserPrompt == "question" {
			if err := stream.Send(&pb.HarnessRoundResponse{ThinkingDelta: "进度"}); err != nil {
				return err
			}
		}
		switch req.Model.UserPrompt {
		case "legacy":
			return status.Error(codes.Unimplemented, "private detail")
		case "complete":
			return stream.Send(&pb.HarnessRoundResponse{Done: true, Turn: &pb.HarnessTurn{Text: "完整正文"}})
		}
		if req.Model.SecretKey != "test-only" || len(req.Tools) != 1 || req.Tools[0].Name != "delegate" {
			t.Error("stream did not receive authorized model or tools")
		}
		if err := stream.Send(&pb.HarnessRoundResponse{TextDelta: "请"}); err != nil {
			return err
		}
		select {
		case <-first: // A consumer must see the first delta before completion.
		case <-stream.Context().Done():
			return stream.Context().Err()
		}
		if err := stream.Send(&pb.HarnessRoundResponse{TextDelta: " 稍等"}); err != nil {
			return err
		}
		return stream.Send(&pb.HarnessRoundResponse{Done: true, Turn: &pb.HarnessTurn{
			Text: "请 稍等", EncryptedReasoning: []string{"opaque"},
			Calls: []*pb.HarnessCall{{Id: "one", Name: "delegate", Arguments: []byte(`{"task":"private"}`), Signature: "sig"}},
		}})
	}
	db, q := modelFixture(t, fake)
	var got []string
	onText := func(delta string) error {
		got = append(got, delta)
		if len(got) == 1 {
			close(first)
		}
		return nil
	}
	turn, err := llm.GenerateStream(ctx, db, q, onText)
	if err != nil || turn.Text != "请 稍等" || !slices.Equal(got, []string{"请", " 稍等"}) ||
		len(turn.Calls) != 1 || turn.Calls[0].Signature != "sig" || !slices.Equal(turn.EncryptedReasoning, []string{"opaque"}) {
		t.Fatalf("unexpected public deltas or missing internal state: %v", err)
	}
	q.Query = "complete"
	turn, err = llm.GenerateStream(ctx, db, q, onText)
	if err != nil || turn.Text != "完整正文" || len(got) != 2 || fake.calls.Load() != 0 {
		t.Fatalf("complete turn without deltas failed: %v", err)
	}
	q.Query = "legacy"
	turn, err = llm.GenerateStream(ctx, db, q, onText)
	if err != nil || turn.Text != "complete" || len(got) != 2 || fake.calls.Load() != 1 {
		t.Fatalf("missing single unary fallback: %v", err)
	}
}

func TestHarnessModelStreamThinking(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	received := make(chan struct{})
	fake := &streamStub{stub: &stub{t: t}}
	fake.send = func(req *pb.HarnessRoundRequest, stream pb.InferenceService_HarnessRoundStreamServer) error {
		if !req.IncludeThinking {
			t.Error("missing opt-in for separate progress frames")
		}
		if len(req.History) > 0 {
			h := req.History[0]
			if h.Text != "正文" || len(h.Calls) != 1 || h.Calls[0].Signature != "signed" ||
				!slices.Equal(h.EncryptedReasoning, []string{"opaque"}) || strings.Contains(h.String(), "进度") {
				t.Error("provider progress entered the replay history or opaque state was lost")
			}
			return stream.Send(&pb.HarnessRoundResponse{Done: true, Turn: &pb.HarnessTurn{Text: "结束"}})
		}
		if err := stream.Send(&pb.HarnessRoundResponse{ThinkingDelta: "进度一"}); err != nil {
			return err
		}
		select {
		case <-received: // The callback must run before the first text frame.
		case <-stream.Context().Done():
			return stream.Context().Err()
		}
		for _, f := range []*pb.HarnessRoundResponse{
			{TextDelta: "正"}, {ThinkingDelta: "进度二"}, {TextDelta: "文"},
			{Done: true, Turn: &pb.HarnessTurn{
				Text: "正文", EncryptedReasoning: []string{"opaque"},
				Calls: []*pb.HarnessCall{{Id: "job", Name: "delegate", Arguments: []byte(`{"task":"private"}`), Signature: "signed"}},
			}},
		} {
			if err := stream.Send(f); err != nil {
				return err
			}
		}
		return nil
	}
	db, q := modelFixture(t, fake)
	var got []string
	onThinking := func(s string) error {
		if len(got) == 0 {
			close(received)
		}
		got = append(got, "thinking:"+s)
		return nil
	}
	turn, err := llm.GenerateStreamWithThinking(ctx, db, q, func(s string) error {
		got = append(got, "text:"+s)
		return nil
	}, onThinking)
	if err != nil || turn.Text != "正文" || len(turn.Calls) != 1 ||
		!slices.Equal(got, []string{"thinking:进度一", "text:正", "thinking:进度二", "text:文"}) {
		t.Fatalf("progress and answer frames were not separated: %v", err)
	}
	turn.Results = []string{"result"}
	q.History = []llm.Turn{turn}
	last, err := llm.GenerateStreamWithThinking(ctx, db, q, nil, onThinking)
	if err != nil || last.Text != "结束" || len(got) != 4 || fake.calls.Load() != 0 {
		t.Fatalf("older service without progress did not complete normally: %v", err)
	}
}

func TestHarnessModelStreamRejectsMalformed(t *testing.T) {
	type frame = pb.HarnessRoundResponse
	delta := &frame{TextDelta: "a"}
	progress := &frame{ThinkingDelta: "b"}
	final := &frame{Done: true, Turn: &pb.HarnessTurn{Text: "a"}}
	unimplemented := status.Error(codes.Unimplemented, "private detail")
	call := func(id, name, args string) *pb.HarnessCall {
		return &pb.HarnessCall{Id: id, Name: name, Arguments: []byte(args)}
	}
	withCalls := func(calls ...*pb.HarnessCall) *frame {
		return &frame{Done: true, Turn: &pb.HarnessTurn{Calls: calls}}
	}
	valid := call("one", "delegate", "{}")
	tooMany := make([]*pb.HarnessCall, 65)
	for i := range tooMany {
		tooMany[i] = call(strconv.Itoa(i), "delegate", "{}")
	}
	large := &frame{TextDelta: strings.Repeat("x", 2<<20)}
	for _, tc := range []struct {
		name      string
		frames    []*frame
		trailers  error
		callbacks int
	}{
		{"empty", nil, nil, 0},
		{"truncated", []*frame{delta}, nil, 1},
		{"duplicate-final", []*frame{final, final}, nil, 0},
		{"after-final", []*frame{final, delta}, nil, 0},
		{"missing-turn", []*frame{{Done: true}}, nil, 0},
		{"empty-turn", []*frame{{Done: true, Turn: &pb.HarnessTurn{}}}, nil, 0},
		{"empty-delta", []*frame{{}, final}, nil, 0},
		{"mixed-final", []*frame{{Done: true, Turn: final.Turn, TextDelta: "a"}}, nil, 0},
		{"progress-final", []*frame{{Done: true, Turn: final.Turn, ThinkingDelta: "b"}}, nil, 0},
		{"progress-after-final", []*frame{final, progress}, nil, 0},
		{"progress-and-text", []*frame{{TextDelta: "a", ThinkingDelta: "b"}, final}, nil, 0},
		{"progress-with-turn", []*frame{{Turn: final.Turn, ThinkingDelta: "b"}, final}, nil, 0},
		{"progress-only", []*frame{progress}, nil, 0},
		{"oversized-progress", []*frame{{ThinkingDelta: strings.Repeat("x", 128<<10)}, progress, final}, nil, 0},
		{"premature-turn", []*frame{{Turn: withCalls(valid).Turn, TextDelta: "private"}}, nil, 0},
		{"different-text", []*frame{{TextDelta: "b"}, final}, nil, 1},
		{"oversized", []*frame{large, large, delta}, nil, 2},
		{"unknown-tool", []*frame{withCalls(call("one", "other", "{}"))}, nil, 0},
		{"invalid-arguments", []*frame{withCalls(call("one", "delegate", "[]"))}, nil, 0},
		{"duplicate-id", []*frame{withCalls(valid, valid)}, nil, 0},
		{"too-many-tools", []*frame{withCalls(tooMany...)}, nil, 0},
		{"results", []*frame{{Done: true, Turn: &pb.HarnessTurn{Text: "a", Results: []string{"private"}}}}, nil, 0},
		{"provider-error", nil, status.Error(codes.Internal, "private detail"), 0},
		{"no-replay-after-delta", []*frame{delta}, unimplemented, 1},
		{"no-replay-after-progress", []*frame{progress}, unimplemented, 0},
		{"no-replay-after-final", []*frame{final}, unimplemented, 0},
		{"error-trailers", []*frame{delta, final}, status.Error(codes.Aborted, "private detail"), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &streamStub{stub: &stub{t: t}, send: func(_ *pb.HarnessRoundRequest, stream pb.InferenceService_HarnessRoundStreamServer) error {
				for _, f := range tc.frames {
					if err := stream.Send(f); err != nil {
						return err
					}
				}
				return tc.trailers
			}}
			db, q := modelFixture(t, fake)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var count int
			turn, err := llm.GenerateStream(ctx, db, q, func(string) error { count++; return nil })
			want := llm.ErrInvalid
			if tc.trailers != nil {
				want = llm.ErrUnavailable
			}
			if err != want || turn.Text != "" || len(turn.Calls)+len(turn.EncryptedReasoning) != 0 || count != tc.callbacks || fake.calls.Load() != 0 {
				t.Fatalf("invalid round escaped or replayed: callbacks=%d err=%v", count, err)
			}
		})
	}
}

func TestHarnessModelStreamCancellation(t *testing.T) {
	for _, mode := range []string{"callback", "thinking-callback", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			stopped := make(chan struct{})
			fake := &streamStub{stub: &stub{t: t}, send: func(_ *pb.HarnessRoundRequest, stream pb.InferenceService_HarnessRoundStreamServer) error {
				defer close(stopped)
				frame := &pb.HarnessRoundResponse{TextDelta: "a"}
				if mode == "thinking-callback" {
					frame = &pb.HarnessRoundResponse{ThinkingDelta: "b"}
				}
				if err := stream.Send(frame); err != nil {
					return err
				}
				<-stream.Context().Done()
				return stream.Context().Err()
			}}
			db, q := modelFixture(t, fake)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			want := status.Error(codes.Unimplemented, "consumer stopped")
			if mode == "cancel" {
				want = context.Canceled
			}
			turn, err := llm.GenerateStreamWithThinking(ctx, db, q, func(string) error {
				if mode == "cancel" {
					cancel()
					return nil
				}
				return want
			}, func(string) error { return want })
			if !errors.Is(err, want) || turn.Text != "" || fake.calls.Load() != 0 {
				t.Fatalf("consumer error lost or replayed: %v", err)
			}
			select {
			case <-stopped:
			case <-time.After(2 * time.Second):
				t.Fatal("producer still running after consumer stopped")
			}
		})
	}
}
