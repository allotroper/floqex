package add_document_index

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/allotroper/floqex/microservice/app/define"
	"github.com/allotroper/floqex/microservice/app/rpc/pb/client/callback"
	"github.com/allotroper/floqex/microservice/library/deepcore/cleaner"
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/index_processor"
	"github.com/allotroper/floqex/microservice/library/deepcore/model"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/base/tokenizers"
	"github.com/allotroper/floqex/microservice/library/deepcore/store"
	"github.com/allotroper/floqex/microservice/library/grpc"
	"github.com/allotroper/floqex/microservice/library/hash"
	"github.com/allotroper/floqex/microservice/library/logger"
	"github.com/allotroper/floqex/microservice/library/timezone"
	"github.com/spf13/cast"
	"strconv"
	"sync"
)

const AddDocumentIndicesQueue = "indexing"

type AddDocumentIndicesJob struct {
	Document store.Document `json:"document"`
	Dataset  store.Dataset  `json:"dataset"`
	Segments []struct {
		SegmentId string        `json:"segment_id"`
		Segment   store.Segment `json:"segment"`
	} `json:"segments"`
	UserId    string `json:"user_id"`
	IndexType string `json:"index_type"`
}

var callbackClient callback.CallbackServiceClient

func (j *AddDocumentIndicesJob) Handle() {
	logger.InfoString("AddDocumentIndicesJob", "Handle Start", fmt.Sprintf("Dataset ID : %s, Document ID: %s", j.Dataset.ID, j.Document.ID))
	RunAt := timezone.Now()

	callbackClient = callback.NewCallbackServiceClient(grpc.Connection)

	segments := []store.Segment{}
	for _, segment := range j.Segments {
		segments = append(segments, segment.Segment)
	}

	if j.Dataset.IndexingMethod == store.IndexingMethodExpensive {
		indexProcessor := index_processor.Init(j.IndexType)
		response, err := callbackClient.UpdateDocumentStatus(context.Background(), &callback.UpdateDocumentStatusRequest{
			DocumentId: j.Document.ID,
			UserId:     j.UserId,
			Status:     document.IndexStatusParsing,
		})

		if err != nil || response.Status != define.ResponseStatusSuccess {
			logger.ErrorString("AddDocumentIndicesJob", "Handle", fmt.Sprintf("UpdateDocumentStatus Error: %v", err))
			j.rollback()
			return
		}

		docs := j.transform(segments)
		if j.Dataset.Collection.Name == "" {
			response, err := callbackClient.GetDatasetCollection(context.Background(), &callback.GetDatasetCollectionRequest{
				DatasetId: j.Dataset.ID,
			})

			if err != nil || response.Status != define.ResponseStatusSuccess {
				logger.ErrorString("AddDocumentIndicesJob", "deal", fmt.Sprintf("GetDataSetCollection Error: %v", err))
				j.rollback()
				return
			}

			j.Dataset.Collection.Name = response.Data
		}

		response, err = callbackClient.UpdateDocumentStatus(context.Background(), &callback.UpdateDocumentStatusRequest{
			DocumentId: j.Document.ID,
			UserId:     j.UserId,
			Status:     document.IndexStatusIndexing,
		})

		if err != nil || response.Status != define.ResponseStatusSuccess {
			logger.ErrorString("AddDocumentIndicesJob", "deal", fmt.Sprintf("UpdateDocumentStatus Error: %v", err))
			j.rollback()
			return
		}

		j.deal(indexProcessor, docs)
	}

	endAt := timezone.Now()
	logger.InfoString("AddDocumentIndicesJob", "Handle", fmt.Sprintf("Processed dataset: %s, document: %s, latency: %s", j.Dataset.ID, j.Document.ID, endAt.Sub(RunAt)))
}

func (j *AddDocumentIndicesJob) transform(segments []store.Segment) []document.Document {
	docNodes := []document.Document{}
	for _, segment := range segments {
		docNode := document.Document{}
		docNode.MetaData.DocumentId = segment.IndexNodeId
		docNode.MetaData.DocumentHash = segment.IndexNodeHash
		docNode.MetaData.SegmentType = index_processor.IndexTypeParagraph
		docNode.PageContent = cleaner.RemoveLeadingSymbols(segment.Content)
		if docNode.PageContent == "" {
			continue
		}
		docNodes = append(docNodes, docNode)
	}
	return docNodes
}

func (j *AddDocumentIndicesJob) deal(
	indexProcessor index_processor.IndexProcessor, docs []document.Document,
) {
	var entity *model.Entity
	if j.Dataset.IndexingMethod == store.IndexingMethodExpensive {
		if j.Dataset.Provider != "" {
			entity = model.NewEntity(j.Dataset.Provider, j.Dataset.Model, model.TextEmbedding)
		} else {
			entity = model.NewDefaultEntity(model.TextEmbedding)
		}
	}

	tokens := 0

	var wg sync.WaitGroup
	const maxWorkers = 10
	workerChannel := make(chan struct{}, maxWorkers)

	if j.Dataset.IndexingMethod == store.IndexingMethodExpensive {
		docGroups := make(map[int][]document.Document, maxWorkers)
		for _, doc := range docs {
			textHash := hash.TextHash(doc.PageContent)
			hashInt, _ := strconv.ParseInt(textHash, 16, 0)
			groupIndex := int(hashInt) % maxWorkers
			docGroups[groupIndex] = append(docGroups[groupIndex], doc)
		}

		if j.Dataset.Collection.Name == "" {
			response, err := callbackClient.GetDatasetCollection(context.Background(), &callback.GetDatasetCollectionRequest{
				DatasetId: j.Dataset.ID,
			})

			if err != nil || response.Status != define.ResponseStatusSuccess {
				logger.ErrorString("AddDocumentIndicesJob", "deal", fmt.Sprintf("GetDataSetCollection Error: %v", err))
				return
			}

			j.Dataset.Collection.Name = response.Data
		}

		for _, chunkDoc := range docGroups {
			if len(chunkDoc) == 0 {
				continue
			}
			wg.Add(1)
			workerChannel <- struct{}{}

			go func(chunkDoc []document.Document) {
				defer func() {
					<-workerChannel
					wg.Done()
				}()

				tokens += j.processChunkDoc(indexProcessor, chunkDoc, entity)
			}(chunkDoc)
		}
	}

	wg.Wait()

	response, err := callbackClient.UpdateDocumentStatus(context.Background(), &callback.UpdateDocumentStatusRequest{
		DocumentId: j.Document.ID,
		UserId:     j.UserId,
		Status:     document.IndexStatusDone,
		Tokens:     cast.ToInt64(tokens),
	})

	if err != nil || response.Status != define.ResponseStatusSuccess {
		logger.ErrorString("AddDocumentIndicesJob", "Handle", fmt.Sprintf("UpdateDocumentStatus Error: %v", err))
		return
	}
}

func (j *AddDocumentIndicesJob) processChunkDoc(
	indexProcessor index_processor.IndexProcessor, chunkDocs []document.Document, entity *model.Entity,
) (tokens int) {
	tokens = 0

	if entity != nil {
		for _, doc := range chunkDocs {
			tokens += tokenizers.GetNumTokensByModel(entity.Model, doc.PageContent)
		}
	}

	status := document.IndexStatusDone
	err := indexProcessor.Load(j.Dataset, chunkDocs, map[string]interface{}{
		"embedder_callback_conn": grpc.Connection,
	})
	if err != nil {
		status = document.IndexStatusFailed
	}

	var documentIds []string
	for _, doc := range chunkDocs {
		documentIds = append(documentIds, doc.MetaData.DocumentId)
	}

	nodeIds, _ := json.Marshal(documentIds)

	response, err := callbackClient.UpdateDocumentSegmentsStatus(context.Background(), &callback.UpdateDocumentSegmentsStatusRequest{
		DocumentId: j.Document.ID,
		UserId:     j.UserId,
		Status:     status,
		NodeIds:    string(nodeIds),
	})
	if err != nil || response.Status != define.ResponseStatusSuccess {
		logger.ErrorString("AddDocumentIndicesJob", "Handle", fmt.Sprintf("UpdateDocumentSegmentsStatus Error: %v", err))
		return
	}

	return tokens
}

func (j *AddDocumentIndicesJob) rollback() {
	_, _ = callbackClient.UpdateDocumentStatus(context.Background(), &callback.UpdateDocumentStatusRequest{
		DocumentId: j.Document.ID,
		UserId:     j.UserId,
		Status:     document.IndexStatusFailed,
	})
}
