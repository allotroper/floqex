package update_segment_index

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/allotroper/floqex/microservice/app/define"
	"github.com/allotroper/floqex/microservice/app/rpc/pb/client/callback"
	"github.com/allotroper/floqex/microservice/library/deepcore/cleaner"
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/index_processor"
	"github.com/allotroper/floqex/microservice/library/deepcore/store"
	"github.com/allotroper/floqex/microservice/library/deepcore/vector"
	"github.com/allotroper/floqex/microservice/library/grpc"
	"github.com/allotroper/floqex/microservice/library/logger"
	"github.com/allotroper/floqex/microservice/library/timezone"
)

const UpdateSegmentIndicesQueue = "indexing"

type UpdateSegmentIndicesJob struct {
	SegmentId string        `json:"segment_id"`
	Segment   store.Segment `json:"segment"`
	Dataset   store.Dataset `json:"dataset"`
	IndexType string        `json:"index_type"`
}

func (j *UpdateSegmentIndicesJob) Handle() {
	logger.InfoString("UpdateSegmentIndicesJob", "Handle Start", fmt.Sprintf("Segment ID : %s", j.SegmentId))
	runAt := timezone.Now()

	if j.Dataset.IndexingMethod == store.IndexingMethodExpensive {
		nodeIds, _ := json.Marshal([]string{j.Segment.IndexNodeId})

		client := callback.NewCallbackServiceClient(grpc.Connection)
		response, err := client.UpdateDocumentSegmentsStatus(context.Background(), &callback.UpdateDocumentSegmentsStatusRequest{
			DocumentId: j.Segment.DocumentId,
			UserId:     j.Segment.UserId,
			Status:     document.IndexStatusIndexing,
			NodeIds:    string(nodeIds),
		})
		if err != nil || response.Status != define.ResponseStatusSuccess {
			logger.ErrorString("UpdateSegmentIndicesJob", "Handle", fmt.Sprintf("Callback Error(UpdateDocumentSegmentsStatus): %v", err))
			return
		}

		indexProcessor := index_processor.Init(j.IndexType)
		err = indexProcessor.Clean(j.Dataset, []string{j.Segment.IndexNodeId}, map[string]interface{}{
			"embedder_callback_conn": grpc.Connection,
		})
		if err != nil {
			logger.ErrorString("UpdateSegmentIndicesJob", "Handle", fmt.Sprintf("Delete Error: %v", err))
			_, _ = client.UpdateDocumentSegmentsStatus(context.Background(), &callback.UpdateDocumentSegmentsStatusRequest{
				DocumentId: j.Segment.DocumentId,
				UserId:     j.Segment.UserId,
				Status:     document.IndexStatusFailed,
				NodeIds:    string(nodeIds),
			})
			return
		}

		doc := document.Document{
			PageContent: cleaner.RemoveLeadingSymbols(j.Segment.Content),
			MetaData: document.MetaData{
				Source:       "custom-edit",
				StartIndex:   j.Segment.Position,
				SegmentType:  index_processor.IndexTypeParagraph,
				DocumentId:   j.Segment.IndexNodeId,
				DocumentHash: j.Segment.IndexNodeHash,
				Keywords:     segmentKeywordsJoined(j.Segment.Keywords),
			},
			Provider: &j.Dataset.Provider,
		}

		v := vector.New(j.Dataset, grpc.Connection)
		err = v.Create([]document.Document{doc})
		if err != nil {
			logger.ErrorString("UpdateSegmentIndicesJob", "Handle", fmt.Sprintf("Create Error: %v", err))
			_, _ = client.UpdateDocumentSegmentsStatus(context.Background(), &callback.UpdateDocumentSegmentsStatusRequest{
				DocumentId: j.Segment.DocumentId,
				UserId:     j.Segment.UserId,
				Status:     document.IndexStatusFailed,
				NodeIds:    string(nodeIds),
			})
			return
		}

		response, err = client.UpdateDocumentSegmentsStatus(context.Background(), &callback.UpdateDocumentSegmentsStatusRequest{
			DocumentId: j.Segment.DocumentId,
			UserId:     j.Segment.UserId,
			Status:     document.IndexStatusDone,
			NodeIds:    string(nodeIds),
		})
		if err != nil || response.Status != define.ResponseStatusSuccess {
			logger.ErrorString("UpdateSegmentIndicesJob", "Handle", fmt.Sprintf("Callback Error(UpdateDocumentSegmentsStatus): %v", err))
			return
		}
	}

	endAt := timezone.Now()
	logger.InfoString("UpdateSegmentIndicesJob", "Handle", fmt.Sprintf("Processed dataset: %s, segment: %s, latency: %s", j.Dataset.ID, j.SegmentId, endAt.Sub(runAt)))
}

func segmentKeywordsJoined(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var kws []string
	if err := json.Unmarshal(raw, &kws); err != nil {
		return ""
	}
	return strings.Join(kws, "/")
}
