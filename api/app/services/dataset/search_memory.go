package dataset

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/allotroper/floqex/api/app/models/core_app_memory_config"
	datasetpb "github.com/allotroper/floqex/api/app/rpc/pb/client/dataset"
	providerSvc "github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/library/deepcore/document"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/grpc"
)

func SearchMemorySegments(ctx context.Context, workspaceID, appID string, collectionName string, retrievalMethod knowledge.RetrievalMethod, query string, segmentType string) ([]document.Document, error) {
	collectionName = strings.TrimSpace(collectionName)
	if collectionName == "" {
		return nil, fmt.Errorf("collection name is empty")
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("query is empty")
	}

	cfg := core_app_memory_config.GetByAppId(appID)
	if cfg.ID == "" {
		return nil, fmt.Errorf("app memory embedding config not found, app_id=%s", appID)
	}
	if cfg.EmbeddingProviderId == "" || cfg.EmbeddingProviderModelId == "" {
		return nil, fmt.Errorf("app memory embedding config is incomplete, app_id=%s", appID)
	}
	providerName, modelName, err := providerSvc.ResolveWorkspaceProviderModel(
		workspaceID,
		cfg.EmbeddingProviderId,
		cfg.EmbeddingProviderModelId,
		constant.TextEmbedding,
	)
	if err != nil {
		return nil, err
	}
	host, secret, err := providerSvc.ResolveWorkspaceProviderRuntimeByID(workspaceID, cfg.EmbeddingProviderId, constant.TextEmbedding)
	if err != nil {
		return nil, err
	}

	ds := store.Dataset{
		ID:              "floqex-memory-search",
		IndexingMethod:  store.IndexingMethodExpensive,
		RetrievalMethod: retrievalMethod,
		Collection:      store.Collection{Name: collectionName},
		Provider:        providerName,
		Model:           modelName,
		ProviderHost:    host,
		ProviderSecret:  secret,
	}

	client := datasetpb.NewDatasetServiceClient(grpc.Connection)
	dsRaw, _ := json.Marshal(ds)
	rmRaw, _ := json.Marshal(retrievalMethod)
	resp, err := client.SearchSegments(ctx, &datasetpb.SearchSegmentsRequest{
		Dataset:         string(dsRaw),
		Query:           query,
		RetrievalMethod: string(rmRaw),
		SegmentType:     strings.TrimSpace(segmentType),
	})
	if err != nil {
		return nil, err
	}

	var docs []document.Document
	if err := json.Unmarshal([]byte(resp.Results), &docs); err != nil {
		return nil, err
	}
	return docs, nil
}
