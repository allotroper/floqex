package inference

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/allotroper/floqex/microservice/app/rpc/pb/server/inference"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/chat"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Service struct {
	inference.UnimplementedInferenceServiceServer
}

var _ inference.InferenceServiceServer = (*Service)(nil)

func chatInput(req *inference.ChatGenerateWorkerRequest) base.ChatGenerateInput {
	input := base.ChatGenerateInput{
		Host:         req.GetHost(),
		SecretKey:    req.GetSecretKey(),
		Model:        req.GetModel(),
		ModelConfigs: req.GetModelConfigs(),
		SystemPrompt: req.GetSystemPrompt(),
		UserPrompt:   req.GetUserPrompt(),
		Prompt:       req.GetPrompt(),
	}
	for _, image := range req.GetImages() {
		input.Images = append(input.Images, base.ImageInput{
			MimeType: image.GetMimeType(), Data: image.GetData(),
			Source: image.GetSource(), Ordinal: image.GetOrdinal(),
		})
	}
	return input
}

func validateVersion(model *inference.ChatGenerateWorkerRequest, vision bool) error {
	n := len(model.GetImages())
	if (n != 0) != vision || n > chat.MaxImages {
		return status.Error(codes.InvalidArgument, "invalid image count for inference method")
	}
	if vision {
		var cfg map[string]json.RawMessage
		if json.Unmarshal([]byte(model.GetModelConfigs()), &cfg) != nil || string(cfg["supports_vision"]) != "true" {
			return status.Error(codes.FailedPrecondition, "model image input is disabled")
		}
	}
	return nil
}

// Preserve useful status categories across RPC without sending upstream bodies.
func chatError(err error) error {
	if errors.Is(err, chat.ErrOutputLimit) {
		return status.Error(codes.ResourceExhausted, "model_output_limit_reached")
	}
	if errors.Is(err, chat.ErrToolsUnsupported) {
		return status.Error(codes.FailedPrecondition, "model_tools_unsupported")
	}
	var upstream chat.HTTPError
	if errors.Is(err, chat.ErrImageInput) {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	if errors.Is(err, chat.ErrImageLimit) {
		return status.Error(codes.ResourceExhausted, err.Error())
	}
	if errors.Is(err, chat.ErrUnreachable) {
		return status.Error(codes.Unavailable, err.Error())
	}
	if !errors.As(err, &upstream) {
		return err
	}
	code := codes.Unavailable
	switch int(upstream) {
	case http.StatusUnauthorized, http.StatusForbidden:
		code = codes.PermissionDenied
	case http.StatusNotFound:
		code = codes.NotFound
	case http.StatusTooManyRequests:
		code = codes.ResourceExhausted
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		code = codes.InvalidArgument
	}
	return status.Error(code, err.Error())
}

func (p *Service) ChatGenerateWorker(ctx context.Context, req *inference.ChatGenerateWorkerRequest) (*inference.ChatGenerateWorkerResponse, error) {
	return generate(ctx, req, false)
}

func (p *Service) ChatGenerateWorkerV2(ctx context.Context, req *inference.ChatGenerateWorkerRequest) (*inference.ChatGenerateWorkerResponse, error) {
	return generate(ctx, req, true)
}

func generate(ctx context.Context, req *inference.ChatGenerateWorkerRequest, vision bool) (*inference.ChatGenerateWorkerResponse, error) {
	if err := validateVersion(req, vision); err != nil {
		return nil, err
	}
	cp, err := model_provider.MakeChatProvider(req.GetProvider())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	answer, think, err := cp.ChatGenerate(ctx, chatInput(req))
	if err != nil {
		return nil, chatError(err)
	}
	return &inference.ChatGenerateWorkerResponse{Answer: answer, Think: think, Done: true}, nil
}

func (p *Service) ChatGenerateStreamWorker(req *inference.ChatGenerateWorkerRequest, stream inference.InferenceService_ChatGenerateStreamWorkerServer) error {
	return generateStream(req, stream, false)
}

func (p *Service) ChatGenerateStreamWorkerV2(req *inference.ChatGenerateWorkerRequest, stream inference.InferenceService_ChatGenerateStreamWorkerV2Server) error {
	return generateStream(req, stream, true)
}

func generateStream(req *inference.ChatGenerateWorkerRequest, stream inference.InferenceService_ChatGenerateStreamWorkerServer, vision bool) error {
	if err := validateVersion(req, vision); err != nil {
		return err
	}
	cp, err := model_provider.MakeChatProvider(req.GetProvider())
	if err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	answer, think, err := cp.ChatGenerateStream(stream.Context(), chatInput(req), func(text string) error {
		return stream.Send(&inference.ChatGenerateWorkerResponse{Append: text})
	}, func(text string) error {
		return stream.Send(&inference.ChatGenerateWorkerResponse{ThinkAppend: text})
	})
	if err != nil {
		return chatError(err)
	}
	return stream.Send(&inference.ChatGenerateWorkerResponse{Answer: answer, Think: think, Done: true})
}

// Retain the RPC for older clients, but never run scripts in the inference process.
func (p *Service) CodeExecuteWorker(context.Context, *inference.CodeExecuteWorkerRequest) (*inference.CodeExecuteWorkerResponse, error) {
	return nil, status.Error(codes.FailedPrecondition, "共享代码执行已停用，请升级 API 并配置隔离沙箱")
}
