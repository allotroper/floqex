package create_segment_index

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/allotroper/floqex/microservice/app/define"
	"github.com/allotroper/floqex/microservice/app/rpc/pb/client/callback"
	"github.com/allotroper/floqex/microservice/library/deepcore/cleaner"
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/index_processor"
	"github.com/allotroper/floqex/microservice/library/deepcore/store"
	"github.com/allotroper/floqex/microservice/library/grpc"
	"github.com/allotroper/floqex/microservice/library/logger"
	"github.com/allotroper/floqex/microservice/library/timezone"
)

const CreateSegmentIndicesQueue = "default"

type CreateSegmentIndicesJob struct {
	Document  store.Document `json:"document"`
	Dataset   store.Dataset  `json:"dataset"`
	SegmentId string         `json:"segment_id"`
	Segment   store.Segment  `json:"segment"`
	UserId    string         `json:"user_id"`
}

func (j *CreateSegmentIndicesJob) Handle() {
	logger.InfoString("CreateSegmentIndicesJob", "Handle Start", fmt.Sprintf("Dataset ID : %s, Document ID: %s, Segment ID: %s", j.Dataset.ID, j.Document.ID, j.SegmentId))
	RunAt := timezone.Now()

	if j.Dataset.IndexingMethod == store.IndexingMethodExpensive {
		indexProcessor := index_processor.Init(index_processor.IndexTypeParagraph)
		doc := j.transform(j.Segment)
		if doc.MetaData.DocumentId == "" {
			logger.ErrorString("CreateSegmentIndicesJob", "Handle", "Segment Content is empty")
			j.rollback(j.Segment)
			return
		}
		if j.Dataset.Collection.Name == "" {
			client := callback.NewCallbackServiceClient(grpc.Connection)

			response, err := client.GetDatasetCollection(context.Background(), &callback.GetDatasetCollectionRequest{
				DatasetId: j.Dataset.ID,
			})

			if err != nil || response.Status != define.ResponseStatusSuccess {
				logger.ErrorString("CreateSegmentIndicesJob", "deal", fmt.Sprintf("GetDataSetCollection Error: %v", err))
				j.rollback(j.Segment)
				return
			}

			j.Dataset.Collection.Name = response.Data
		}

		err := j.processChunkDoc(indexProcessor, doc)
		if err != nil {
			logger.ErrorString("CreateSegmentIndicesJob", "deal", fmt.Sprintf("ProcessChunkDoc Error: %v", err))
			j.rollback(j.Segment)
			return
		}
	}

	endAt := timezone.Now()
	logger.InfoString("CreateSegmentIndicesJob", "Handle", fmt.Sprintf("Processed dataset: %s, segment: %s, latency: %s", j.Dataset.ID, j.SegmentId, endAt.Sub(RunAt)))
}

func (j *CreateSegmentIndicesJob) transform(segment store.Segment) document.Document {
	docNode := document.Document{}
	docNode.MetaData.DocumentId = segment.IndexNodeId
	docNode.MetaData.DocumentHash = segment.IndexNodeHash
	docNode.MetaData.SegmentType = index_processor.IndexTypeParagraph
	docNode.PageContent = cleaner.RemoveLeadingSymbols(segment.Content)
	if docNode.PageContent == "" {
		return document.Document{}
	}
	return docNode
}

func (j *CreateSegmentIndicesJob) processChunkDoc(
	indexProcessor index_processor.IndexProcessor, chunkDoc document.Document,
) error {

	err := indexProcessor.Load(j.Dataset, []document.Document{chunkDoc}, map[string]interface{}{
		"embedder_callback_conn": grpc.Connection,
	})
	if err != nil {
		logger.ErrorString("CreateSegmentIndicesJob", "processChunkDoc", fmt.Sprintf("Load Error: %v", err))
		return err
	}

	nodeIds, _ := json.Marshal([]string{chunkDoc.MetaData.DocumentId})

	client := callback.NewCallbackServiceClient(grpc.Connection)
	response, err := client.UpdateDocumentSegmentsStatus(context.Background(), &callback.UpdateDocumentSegmentsStatusRequest{
		DocumentId: j.Document.ID,
		UserId:     j.UserId,
		Status:     document.IndexStatusDone,
		NodeIds:    string(nodeIds),
	})
	if err != nil || response.Status != define.ResponseStatusSuccess {
		logger.ErrorString("CreateSegmentIndicesJob", "Handle", fmt.Sprintf("UpdateDocumentSegmentsStatus Error: %v", err))
		return err
	}

	return nil
}

func (j *CreateSegmentIndicesJob) rollback(segment store.Segment) {
	nodeIds, _ := json.Marshal([]string{j.Segment.IndexNodeId})

	client := callback.NewCallbackServiceClient(grpc.Connection)
	_, _ = client.UpdateDocumentSegmentsStatus(context.Background(), &callback.UpdateDocumentSegmentsStatusRequest{
		DocumentId: j.Document.ID,
		UserId:     j.UserId,
		Status:     document.IndexStatusFailed,
		NodeIds:    string(nodeIds),
	})
}
