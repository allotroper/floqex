package dataset

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/allotroper/floqex/api/app/models/core_app_memory_config"
	datasetpb "github.com/allotroper/floqex/api/app/rpc/pb/client/dataset"
	providerSvc "github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/grpc"
)

type WriteSegmentPayload struct {
	IndexNodeID   string   `json:"index_node_id"`
	IndexNodeHash string   `json:"index_node_hash"`
	Keywords      []string `json:"keywords,omitempty"`
}

type WriteSegmentOption struct {
	IndexNodeID   string   `json:"index_node_id,omitempty"`
	IndexNodeHash string   `json:"index_node_hash,omitempty"`
	Source        string   `json:"source,omitempty"`
	StartIndex    int      `json:"start_index,omitempty"`
	SegmentType   string   `json:"segment_type,omitempty"`
	Keywords      []string `json:"keywords,omitempty"`
	IsAutoKeyword bool     `json:"is_auto_keyword,omitempty"`
}

func WriteSegment(ctx context.Context, workspaceID, appID string, ds store.Dataset, content string, opt WriteSegmentOption) (WriteSegmentPayload, error) {
	if ds.Collection.Name == "" {
		return WriteSegmentPayload{}, fmt.Errorf("dataset collection name is empty")
	}
	if content == "" {
		return WriteSegmentPayload{}, fmt.Errorf("segment content is empty")
	}

	cfg := core_app_memory_config.GetByAppId(appID)
	if cfg.ID == "" {
		return WriteSegmentPayload{}, fmt.Errorf("app memory embedding config not found, app_id=%s", appID)
	}
	if cfg.EmbeddingProviderId == "" || cfg.EmbeddingProviderModelId == "" {
		return WriteSegmentPayload{}, fmt.Errorf("app memory embedding config is incomplete, app_id=%s", appID)
	}
	providerName, modelName, err := providerSvc.ResolveWorkspaceProviderModel(
		workspaceID,
		cfg.EmbeddingProviderId,
		cfg.EmbeddingProviderModelId,
		constant.TextEmbedding,
	)
	if err != nil {
		return WriteSegmentPayload{}, err
	}
	host, secret, err := providerSvc.ResolveWorkspaceProviderRuntimeByID(workspaceID, cfg.EmbeddingProviderId, constant.TextEmbedding)
	if err != nil {
		return WriteSegmentPayload{}, err
	}
	ds.Provider = providerName
	ds.Model = modelName
	ds.ProviderHost = host
	ds.ProviderSecret = secret

	client := datasetpb.NewDatasetServiceClient(grpc.Connection)
	dsRaw, _ := json.Marshal(ds)
	resp, err := client.WriteSegment(ctx, &datasetpb.WriteSegmentRequest{
		Dataset:       string(dsRaw),
		Content:       content,
		IndexNodeId:   opt.IndexNodeID,
		IndexNodeHash: opt.IndexNodeHash,
		Source:        strings.TrimSpace(opt.Source),
		StartIndex:    int32(opt.StartIndex),
		SegmentType:   strings.TrimSpace(opt.SegmentType),
		Keywords:      opt.Keywords,
		IsAutoKeyword: opt.IsAutoKeyword,
	})
	if err != nil {
		return WriteSegmentPayload{}, err
	}

	out := WriteSegmentPayload{
		IndexNodeID:   resp.IndexNodeId,
		IndexNodeHash: resp.IndexNodeHash,
		Keywords:      resp.GetKeywords(),
	}
	if out.IndexNodeID == "" || out.IndexNodeHash == "" {
		return WriteSegmentPayload{}, fmt.Errorf("write segment response missing index node info")
	}
	return out, nil
}
