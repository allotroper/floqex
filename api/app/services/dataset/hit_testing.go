package dataset

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/app/models/core_dataset_document_segment"
	"github.com/allotroper/floqex/api/app/rpc/pb/client/dataset"
	"github.com/allotroper/floqex/api/library/deepcore/document"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/grpc"
)

type HitTestingResult struct {
	Metadata document.MetaData                                        `json:"metadata"`
	Segment  core_dataset_document_segment.CoreDatasetDocumentSegment `json:"segment"`
}

func HitTesting(ds core_dataset.CoreDataset, query string, retrievalMethod knowledge.RetrievalMethod) ([]HitTestingResult, error) {
	if ds.DatasetType == core_dataset.DatasetTypeImage {
		return nil, exceptions.ErrInvalidArgument
	}
	client := dataset.NewDatasetServiceClient(grpc.Connection)

	dsPayload := store.Dataset{
		ID:              ds.ID,
		IndexingMethod:  ds.IndexingMethod,
		RetrievalMethod: *ds.RetrievalMethodStruct,
		Provider:        ds.Provider,
		Model:           *ds.Model,
	}
	attachEmbeddingProviderRuntime(ds.WorkspaceId, &dsPayload, retrievalMethod)
	if err := attachRerankProviderRuntime(context.Background(), ds.WorkspaceId, &dsPayload, &retrievalMethod); err != nil {
		return nil, err
	}
	dsJson, _ := json.Marshal(dsPayload)

	retrievalMethodJson, _ := json.Marshal(retrievalMethod)

	resp, err := client.HitTesting(context.Background(), &dataset.HitTestingRequest{
		Dataset:         string(dsJson),
		Query:           query,
		RetrievalMethod: string(retrievalMethodJson),
	})
	if err != nil {
		return nil, err
	}

	var docs []document.Document
	_ = json.Unmarshal([]byte(resp.Results), &docs)

	docNodeIds := []string{}
	docMetaData := map[string]document.MetaData{}
	for _, doc := range docs {
		docNodeIds = append(docNodeIds, doc.MetaData.DocumentId)
		docMetaData[doc.MetaData.DocumentId] = doc.MetaData
	}

	segments := core_dataset_document_segment.AllMultiWithDocument(map[string]interface{}{
		"index_node_id": docNodeIds,
	})

	results := []HitTestingResult{}
	for _, segment := range segments {
		results = append(results, HitTestingResult{
			Metadata: docMetaData[segment.IndexNodeId],
			Segment:  segment,
		})
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].Metadata.Score > results[j].Metadata.Score
	})

	return results, nil
}
