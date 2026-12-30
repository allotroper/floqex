package dataset

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	datasetpb "github.com/allotroper/floqex/api/app/rpc/pb/client/dataset"
	"github.com/allotroper/floqex/api/library/deepcore/document"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/grpc"
)

func SearchSegments(ctx context.Context, ds core_dataset.CoreDataset, query string, retrievalMethod knowledge.RetrievalMethod) ([]document.Document, error) {
	if ds.DatasetType == core_dataset.DatasetTypeImage {
		return nil, exceptions.ErrInvalidArgument
	}
	if ds.ID == "" {
		return nil, fmt.Errorf("dataset id is empty")
	}
	if ds.Model == nil || *ds.Model == "" {
		return nil, fmt.Errorf("dataset model is empty")
	}
	if ds.RetrievalMethodStruct == nil {
		return nil, fmt.Errorf("dataset retrieval_method is empty")
	}
	if query == "" {
		return nil, fmt.Errorf("query is empty")
	}

	client := datasetpb.NewDatasetServiceClient(grpc.Connection)

	dsPayload := store.Dataset{
		ID:              ds.ID,
		IndexingMethod:  ds.IndexingMethod,
		RetrievalMethod: *ds.RetrievalMethodStruct,
		Provider:        ds.Provider,
		Model:           *ds.Model,
	}
	attachEmbeddingProviderRuntime(ds.WorkspaceId, &dsPayload, retrievalMethod)
	if err := attachRerankProviderRuntime(ctx, ds.WorkspaceId, &dsPayload, &retrievalMethod); err != nil {
		return nil, err
	}
	dsJson, _ := json.Marshal(dsPayload)
	retrievalMethodJson, _ := json.Marshal(retrievalMethod)

	resp, err := client.SearchSegments(ctx, &datasetpb.SearchSegmentsRequest{
		Dataset:         string(dsJson),
		Query:           query,
		RetrievalMethod: string(retrievalMethodJson),
	})
	if err != nil {
		return nil, err
	}

	var docs []document.Document
	if err := json.Unmarshal([]byte(resp.Results), &docs); err != nil {
		return nil, fmt.Errorf("知识库检索结果格式错误")
	}

	sort.Slice(docs, func(i, j int) bool {
		return docs[i].MetaData.Score > docs[j].MetaData.Score
	})
	return docs, nil
}
