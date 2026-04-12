package inference

import (
	"context"
	"strings"
	"time"

	"github.com/allotroper/floqex/microservice/app/rpc/pb/server/inference"
	"github.com/allotroper/floqex/microservice/library/deepcore/code_executor"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/base"
)

type Service struct {
	inference.UnimplementedInferenceServiceServer
}

var _ inference.InferenceServiceServer = (*Service)(nil)

func (p *Service) ChatGenerateWorker(ctx context.Context, req *inference.ChatGenerateWorkerRequest) (*inference.ChatGenerateWorkerResponse, error) {
	cp, err := model_provider.MakeChatProvider(req.GetProvider())
	if err != nil {
		return nil, err
	}
	answer, think, err := cp.ChatGenerate(ctx, base.ChatGenerateInput{
		Host:         req.GetHost(),
		SecretKey:    req.GetSecretKey(),
		Model:        req.GetModel(),
		ModelConfigs: req.GetModelConfigs(),
		SystemPrompt: req.GetSystemPrompt(),
		UserPrompt:   req.GetUserPrompt(),
		Prompt:       req.GetPrompt(),
	})
	if err != nil {
		return nil, err
	}
	return &inference.ChatGenerateWorkerResponse{
		Answer: answer,
		Think:  think,
		Done:   true,
	}, nil
}

func (p *Service) ChatGenerateStreamWorker(req *inference.ChatGenerateWorkerRequest, stream inference.InferenceService_ChatGenerateStreamWorkerServer) error {
	cp, err := model_provider.MakeChatProvider(req.GetProvider())
	if err != nil {
		return err
	}
	answer, think, err := cp.ChatGenerateStream(stream.Context(), base.ChatGenerateInput{
		Host:         req.GetHost(),
		SecretKey:    req.GetSecretKey(),
		Model:        req.GetModel(),
		ModelConfigs: req.GetModelConfigs(),
		SystemPrompt: req.GetSystemPrompt(),
		UserPrompt:   req.GetUserPrompt(),
		Prompt:       req.GetPrompt(),
	}, func(text string) error {
		return stream.Send(&inference.ChatGenerateWorkerResponse{
			Append: text,
			Done:   false,
		})
	}, func(text string) error {
		return stream.Send(&inference.ChatGenerateWorkerResponse{
			ThinkAppend: text,
			Done:        false,
		})
	})
	if err != nil {
		return err
	}
	return stream.Send(&inference.ChatGenerateWorkerResponse{
		Answer: answer,
		Think:  think,
		Done:   true,
	})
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
