package provider

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	inference "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
	"github.com/allotroper/floqex/api/library/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
)

// NewChatRequest resolves both IDs in a single workspace-scoped query. Names
// carried by saved graphs are display metadata, not a source of credentials.
func NewChatRequest(ctx context.Context, workspaceID, providerID, modelID string, params base.ChatParams) (*inference.ChatGenerateWorkerRequest, error) {
	return NewChatRequestDB(ctx, database.DB, workspaceID, providerID, modelID, params)
}

// NewChatRequestDB lets the worker resolve credentials using its own handle.
func NewChatRequestDB(ctx context.Context, db *gorm.DB, workspaceID, providerID, modelID string, params base.ChatParams) (*inference.ChatGenerateWorkerRequest, error) {
	if db == nil {
		return nil, errors.New("chat database unavailable")
	}
	workspaceID, providerID, modelID = strings.TrimSpace(workspaceID), strings.TrimSpace(providerID), strings.TrimSpace(modelID)
	if workspaceID == "" || providerID == "" || modelID == "" {
		return nil, errors.New("workspace_id, provider_id and model_id are required for chat")
	}
	var row struct {
		ProviderName string
		SecretConfig json.RawMessage
		ModelName    string
		Configs      json.RawMessage
	}
	err := db.WithContext(ctx).Table("core_providers AS p").
		Select("p.provider_name, p.secret_config, m.model_name, m.configs").
		Joins("JOIN core_provider_models AS m ON m.provider_id = p.id").
		Where("p.workspace_id = ? AND p.id = ? AND p.is_available = ?", workspaceID, providerID, true).
		Where("m.id = ? AND m.model_type = ? AND m.is_available = ?", modelID, constant.LLM, true).
		Take(&row).Error
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("chat provider or model not found or unavailable in this workspace")
		}
		return nil, errors.New("could not load chat provider")
	}
	p, err := model_provider.Register(row.ProviderName, &row.SecretConfig)
	if err != nil || p.Validate(constant.CREDENTIAL) != nil {
		return nil, errors.New("invalid chat provider credentials")
	}
	p.Model = base.Model{Name: row.ModelName, Type: constant.LLM}
	if p.Validate(constant.MODEL) != nil {
		return nil, errors.New("invalid chat provider model")
	}
	configs, err := base.MergeModelConfigs(row.Configs, params)
	if err != nil {
		return nil, errors.New("invalid chat model configuration")
	}
	return &inference.ChatGenerateWorkerRequest{
		Provider: row.ProviderName, Host: p.Host, SecretKey: p.SecretKey,
		Model: p.Name, ModelConfigs: configs,
	}, nil
}

// GenerateChat requires a complete unary reply before a node consumes its text.
func GenerateChat(ctx context.Context, req *inference.ChatGenerateWorkerRequest) (*inference.ChatGenerateWorkerResponse, error) {
	if grpc.Connection == nil {
		return nil, status.Error(codes.Unavailable, "inference is unavailable")
	}
	resp, err := inference.NewInferenceServiceClient(grpc.Connection).ChatGenerateWorker(ctx, req)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if strings.TrimSpace(resp.GetError()) != "" {
		return nil, errors.New("inference reported a generation error")
	}
	if !resp.GetDone() {
		return nil, errors.New("inference returned an incomplete response")
	}
	return resp, nil
}

// StreamChat forwards deltas, then requires a single completion marker and
// clean RPC termination. A late gRPC error invalidates an earlier done frame.
func StreamChat(ctx context.Context, req *inference.ChatGenerateWorkerRequest, consume func(*inference.ChatGenerateWorkerResponse) error) error {
	if grpc.Connection == nil {
		return status.Error(codes.Unavailable, "inference is unavailable")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	client := inference.NewInferenceServiceClient(grpc.Connection)
	stream, err := client.ChatGenerateStreamWorker(ctx, req)
	received, done := false, false
	for err == nil {
		var resp *inference.ChatGenerateWorkerResponse
		resp, err = stream.Recv()
		if err == io.EOF {
			if !done {
				return errors.New("inference returned an incomplete stream")
			}
			return ctx.Err()
		}
		if err != nil {
			break
		}
		if done {
			return errors.New("inference sent data after completion")
		}
		if strings.TrimSpace(resp.GetError()) != "" {
			return errors.New("inference reported a generation error")
		}
		received, done = true, resp.GetDone()
		if err := consume(resp); err != nil {
			return err
		}
	}
	// Only retry a server that explicitly lacks streaming support. A transport
	// failure or any partial response may have already triggered generation.
	if received || status.Code(err) != codes.Unimplemented {
		return err
	}
	resp, err := GenerateChat(ctx, req)
	if err != nil {
		return err
	}
	return consume(resp)
}
