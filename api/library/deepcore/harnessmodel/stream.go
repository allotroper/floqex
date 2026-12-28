package harnessmodel

import (
	"context"
	"errors"
	"io"
	"strings"

	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/provider"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	maxRoundBytes    = 4 << 20
	maxThinkingBytes = 128 << 10
)

var ErrToolsUnsupported = errors.New("当前模型不支持工具调用，请更换支持工具调用的模型")

func receiveRound(ctx context.Context, client pb.InferenceServiceClient, req *pb.HarnessRoundRequest, onText, onThinking func(string) error) (*pb.HarnessRoundResponse, error) {
	limit := grpc.MaxCallRecvMsgSize(maxRoundBytes)
	vision := len(req.GetModel().GetImages()) != 0
	unary := func() (*pb.HarnessRoundResponse, error) {
		call := client.HarnessRound
		if vision {
			call = client.HarnessRoundV2
		}
		resp, err := call(ctx, req, limit)
		if err != nil {
			if status.Code(err) == codes.FailedPrecondition && status.Convert(err).Message() == "model_tools_unsupported" {
				return nil, ErrToolsUnsupported
			}
			if vision {
				return nil, provider.VisionRPCError(ctx, err)
			}
			return nil, ErrUnavailable
		}
		return resp, nil
	}
	if onText == nil {
		return unary()
	}

	// Closing the request side of a server-streaming RPC does not stop Recv.
	// Cancel on every early exit, including a failed callback.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var stream pb.InferenceService_HarnessRoundStreamClient
	var err error
	if vision {
		stream, err = client.HarnessRoundStreamV2(ctx, req, limit)
	} else {
		stream, err = client.HarnessRoundStream(ctx, req, limit)
	}
	var text strings.Builder
	var thinkingBytes int
	var final *pb.HarnessRoundResponse
	for {
		var frame *pb.HarnessRoundResponse
		if err == nil {
			frame, err = stream.Recv()
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err == io.EOF {
			if final == nil {
				return nil, ErrInvalid
			}
			return final, nil
		}
		if err != nil {
			if status.Code(err) == codes.FailedPrecondition && status.Convert(err).Message() == "model_tools_unsupported" {
				return nil, ErrToolsUnsupported
			}
			if vision {
				return nil, provider.VisionRPCError(ctx, err)
			}
			// An older server may reject this method before sending any
			// frames. Never replay a partially received model invocation.
			if final == nil && text.Len() == 0 && thinkingBytes == 0 && status.Code(err) == codes.Unimplemented {
				return unary()
			}
			return nil, ErrUnavailable
		}
		if final != nil {
			return nil, ErrInvalid
		}
		if frame.Done {
			if frame.Turn == nil || frame.TextDelta != "" || frame.ThinkingDelta != "" || text.Len() > 0 && frame.Turn.Text != text.String() {
				return nil, ErrInvalid
			}
			final = frame
			continue // Recv must still observe successful gRPC trailers.
		}
		if frame.Turn != nil {
			return nil, ErrInvalid
		}
		if progress := frame.ThinkingDelta; progress != "" {
			thinkingBytes += len(progress)
			if frame.TextDelta != "" || thinkingBytes > maxThinkingBytes {
				return nil, ErrInvalid
			}
			if onThinking != nil {
				if err := onThinking(progress); err != nil {
					return nil, err
				}
			}
			continue
		}
		if frame.TextDelta == "" || text.Len()+len(frame.TextDelta) > maxRoundBytes {
			return nil, ErrInvalid
		}
		text.WriteString(frame.TextDelta)
		if err := onText(frame.TextDelta); err != nil {
			return nil, err
		}
	}
}
