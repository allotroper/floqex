package delete_document_index

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/allotroper/floqex/microservice/app/define"
	"github.com/allotroper/floqex/microservice/app/rpc/pb/client/callback"
	"github.com/allotroper/floqex/microservice/library/timezone"
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/index_processor"
	"github.com/allotroper/floqex/microservice/library/deepcore/store"
	"github.com/allotroper/floqex/microservice/library/grpc"
	"github.com/allotroper/floqex/microservice/library/logger"
)

const DeleteDocumentIndicesQueue = "indexing"

type DeleteDocumentIndicesJob struct {
	Document store.Document `json:"document"`
	Segments []struct {
		SegmentId string        `json:"segment_id"`
		Segment   store.Segment `json:"segment"`
	} `json:"segments"`
	Dataset   store.Dataset `json:"dataset"`
	IndexType string        `json:"index_type"`
	Callback  bool          `json:"callback"`
}

func (j *DeleteDocumentIndicesJob) Handle() {
	logger.InfoString("DeleteDocumentIndicesJob", "Handle Start", fmt.Sprintf("Document ID : %s", j.Document.ID))
	runAt := timezone.Now()

	segments := []store.Segment{}
	segmentNodeIds := []string{}
	for _, segment := range j.Segments {
		segments = append(segments, segment.Segment)
		segmentNodeIds = append(segmentNodeIds, segment.Segment.IndexNodeId)
	}

	if j.Dataset.IndexingMethod == store.IndexingMethodExpensive {
		indexProcessor := index_processor.Init(j.IndexType)
		err := indexProcessor.Clean(j.Dataset, segmentNodeIds, map[string]interface{}{
			"embedder_callback_conn": grpc.Connection,
		})
		if err != nil {
			logger.ErrorString("DeleteDocumentIndicesJob", "Handle", fmt.Sprintf("Clean Error: %v", err))
			return
		}
	}

	nodeIds, _ := json.Marshal(segmentNodeIds)

	if j.Callback {
		client := callback.NewCallbackServiceClient(grpc.Connection)
		response, err := client.UpdateDocumentSegmentsStatus(context.Background(), &callback.UpdateDocumentSegmentsStatusRequest{
			DocumentId: j.Document.ID,
			Status:     document.IndexStatusCanceled,
			NodeIds:    string(nodeIds),
		})
		if err != nil || response.Status != define.ResponseStatusSuccess {
			logger.ErrorString("DeleteDocumentIndicesJob", "Handle", fmt.Sprintf("Callback Error(UpdateDocumentSegmentsStatus): %v", err))
			return
		}
	}

	endAt := timezone.Now()
	logger.InfoString("DeleteDocumentIndicesJob", "Handle", fmt.Sprintf("Processed dataset: %s, document: %s, latency: %s", j.Dataset.ID, j.Document.ID, endAt.Sub(runAt)))
}
