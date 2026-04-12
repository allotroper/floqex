package disable_segment_index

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

const DisableSegmentIndicesQueue = "indexing"

type DisableSegmentIndicesJob struct {
	SegmentId string        `json:"segment_id"`
	Segment   store.Segment `json:"segment"`
	Dataset   store.Dataset `json:"dataset"`
	IndexType string        `json:"index_type"`
}

func (j *DisableSegmentIndicesJob) Handle() {
	logger.InfoString("DisableSegmentIndicesJob", "Handle Start", fmt.Sprintf("Segment ID : %s", j.SegmentId))
	runAt := timezone.Now()

	if j.Dataset.IndexingMethod == store.IndexingMethodExpensive {
		indexProcessor := index_processor.Init(j.IndexType)
		err := indexProcessor.Clean(j.Dataset, []string{j.Segment.IndexNodeId}, map[string]interface{}{
			"embedder_callback_conn": grpc.Connection,
		})
		if err != nil {
			logger.ErrorString("DisableSegmentIndicesJob", "Handle", fmt.Sprintf("Clean Error: %v", err))
			return
		}
	}

	nodeIds, _ := json.Marshal([]string{j.Segment.IndexNodeId})

	client := callback.NewCallbackServiceClient(grpc.Connection)
	response, err := client.UpdateDocumentSegmentsStatus(context.Background(), &callback.UpdateDocumentSegmentsStatusRequest{
		DocumentId: j.Segment.DocumentId,
		UserId:     j.Segment.UserId,
		Status:     document.IndexStatusCanceled,
		NodeIds:    string(nodeIds),
	})
	if err != nil || response.Status != define.ResponseStatusSuccess {
		logger.ErrorString("DisableSegmentIndicesJob", "Handle", fmt.Sprintf("Callback Error(UpdateDocumentSegmentsStatus): %v", err))
		return
	}

	endAt := timezone.Now()
	logger.InfoString("DisableSegmentIndicesJob", "Handle", fmt.Sprintf("Processed dataset: %s, segment: %s, latency: %s", j.Dataset.ID, j.SegmentId, endAt.Sub(runAt)))
}
