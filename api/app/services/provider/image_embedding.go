package provider

import (
	"context"

	datasetpb "github.com/allotroper/floqex/api/app/rpc/pb/client/dataset"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
)

func embeddingDimension(configs map[string]any) int {
	switch value := configs["dimension"].(type) {
	case int:
		return value
	case float64:
		if value > 0 && value <= 4096 && value == float64(int(value)) {
			return int(value)
		}
	}
	return 0
}

// ResolveImageEmbedding reads the active model and its credentials in one
// workspace-scoped query. Secrets stay within the server and worker.
func ResolveImageEmbedding(ctx context.Context, workspaceID, providerID, modelID string) (*datasetpb.ImageEmbeddingProfile, error) {
	runtime, err := ResolveModelRuntime(ctx, workspaceID, providerID, modelID, constant.MultimodalEmbedding)
	if err != nil {
		return nil, err
	}
	return &datasetpb.ImageEmbeddingProfile{Host: runtime.Host, SecretKey: runtime.SecretKey, Model: runtime.Model, Dimension: int32(runtime.Dimension)}, nil
}
