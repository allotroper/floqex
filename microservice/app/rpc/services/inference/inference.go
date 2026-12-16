package inference

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/allotroper/floqex/microservice/app/rpc/pb/server/inference"
	"github.com/allotroper/floqex/microservice/library/deepcore/code_executor"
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
	return base.ChatGenerateInput{
		Host:         req.GetHost(),
		SecretKey:    req.GetSecretKey(),
		Model:        req.GetModel(),
		ModelConfigs: req.GetModelConfigs(),
		SystemPrompt: req.GetSystemPrompt(),
		UserPrompt:   req.GetUserPrompt(),
		Prompt:       req.GetPrompt(),
	}
}

// Preserve useful status categories across RPC without sending upstream bodies.
func chatError(err error) error {
	var upstream chat.HTTPError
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

func (p *Service) CodeExecuteWorker(ctx context.Context, req *inference.CodeExecuteWorkerRequest) (*inference.CodeExecuteWorkerResponse, error) {
	lang := strings.ToLower(strings.TrimSpace(req.GetLanguage()))
	if lang == "" {
		lang = "python"
	}
	if lang != "python" && lang != "py" {
		return &inference.CodeExecuteWorkerResponse{
			Error: "only python is supported by current code executor service",
		}, nil
	}

	timeoutSeconds := int(req.GetTimeoutSeconds())
	if timeoutSeconds <= 0 {
		timeoutSeconds = 30
	}
	if timeoutSeconds > 300 {
		timeoutSeconds = 300
	}

	execCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSeconds)*time.Second)
	defer cancel()

	resp, err := code_executor.GetPythonServer().Execute(execCtx, req.GetCode(), req.GetArgsJson())
	if err != nil {
		return &inference.CodeExecuteWorkerResponse{
			Error: err.Error(),
		}, nil
	}
	return &inference.CodeExecuteWorkerResponse{
		ResultJson: resp.ResultJSON,
		Stdout:     resp.Stdout,
		Stderr:     resp.Stderr,
		Error:      resp.Error,
	}, nil
}
