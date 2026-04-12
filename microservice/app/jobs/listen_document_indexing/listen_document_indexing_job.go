package listen_document_indexing

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"

	"github.com/allotroper/floqex/microservice/app/define"
	"github.com/allotroper/floqex/microservice/app/rpc/pb/client/callback"
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/extractor"
	"github.com/allotroper/floqex/microservice/library/deepcore/index_processor"
	"github.com/allotroper/floqex/microservice/library/deepcore/model"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/base/tokenizers"
	"github.com/allotroper/floqex/microservice/library/deepcore/store"
	"github.com/allotroper/floqex/microservice/library/grpc"
	"github.com/allotroper/floqex/microservice/library/hash"
	"github.com/allotroper/floqex/microservice/library/logger"
	"github.com/allotroper/floqex/microservice/library/timezone"
	"github.com/spf13/cast"
)

const ListenDocumentIndexingJobQueue = "indexing"

type ListenDocumentIndexingJob struct {
	Document    store.Document `json:"document"`
	Dataset     store.Dataset  `json:"dataset"`
	WorkSpaceId string         `json:"workspace_id"`
	UserId      string         `json:"user_id"`
}

func (j *ListenDocumentIndexingJob) Handle() {
	logger.InfoString("ListenDocumentIndexingJob", "Handle Start", fmt.Sprintf("Dataset ID : %s, Document ID: %s", j.Dataset.ID, j.Document.ID))
	RunAt := timezone.Now()

	if j.Document.ID != "" {

		client := callback.NewCallbackServiceClient(grpc.Connection)

		response, err := client.UpdateDocumentStatus(context.Background(), &callback.UpdateDocumentStatusRequest{
			DocumentId: j.Document.ID,
			UserId:     j.UserId,
			Status:     document.IndexStatusParsing,
		})

		if err != nil || response.Status != define.ResponseStatusSuccess {
			logger.ErrorString("ListenDocumentIndexingJob", "Handle", fmt.Sprintf("UpdateDocumentStatus Error: %v", err))
			return
		}
	}

	indexProcessor := index_processor.Init(index_processor.IndexTypeParagraph)
	textDocs := j.extract(indexProcessor)
	documents := j.transform(indexProcessor, textDocs)

	if _, err := j.loadSegments(documents); err != nil {
		logger.ErrorString("ListenDocumentIndexingJob", "Handle", fmt.Sprintf("loadSegments Error: %v", err))
		j.updateDocumentStatus(document.IndexStatusFailed, 0)
		return
	}
	if err := j.deal(indexProcessor, documents); err != nil {
		logger.ErrorString("ListenDocumentIndexingJob", "Handle", fmt.Sprintf("deal Error: %v", err))
		j.updateDocumentStatus(document.IndexStatusFailed, 0)
		return
	}

	endAt := timezone.Now()
	logger.InfoString("ListenDocumentIndexingJob", "Handle", fmt.Sprintf("Processed dataset: %s, document: %s, latency: %s", j.Dataset.ID, j.Document.ID, endAt.Sub(RunAt)))
}

func (j *ListenDocumentIndexingJob) extract(indexProcessor index_processor.IndexProcessor) []document.Document {
	var ex extractor.ExtractContainer
	switch j.Document.DataSource.SourceType {
	case extractor.StorageUploadStorage:
		ex = extractor.ExtractContainer{
			StorageType: extractor.StorageUploadStorage,
			UploadFile:  &j.Document.UploadFile,
		}
	default:
		logger.ErrorString("ListenDocumentIndexingJob", "Handle", fmt.Sprintf("Unknown index type: %s", j.Document.DataSource.SourceType))
		return []document.Document{}
	}

	textDocs, err := indexProcessor.Extract(ex, j.Document.ProcessRule.Rule)
	if err != nil {
		logger.ErrorString("ListenDocumentIndexingJob", "Handle", fmt.Sprintf("Extract Error: %v", err))
		return []document.Document{}
	}

	return textDocs
}

func (j *ListenDocumentIndexingJob) transform(indexProcessor index_processor.IndexProcessor, textDocs []document.Document) []document.Document {
	var entity *model.Entity
	if j.Dataset.IndexingMethod == store.IndexingMethodExpensive {
		if j.Dataset.Provider != "" {
			entity = model.NewEntity(j.Dataset.Provider, j.Dataset.Model, model.TextEmbedding)
		} else {
			entity = model.NewDefaultEntity(model.TextEmbedding)
		}
	}

	docs, err := indexProcessor.Transform(textDocs, j.Document.ProcessRule.Rule, entity)
	if err != nil {
		logger.ErrorString("ListenDocumentIndexingJob", "Handle", fmt.Sprintf("Transform Error: %v", err))
		return []document.Document{}
	}

	for i := range docs {
		docs[i].MetaData.SegmentType = index_processor.IndexTypeParagraph
	}
	return docs
}

func (j *ListenDocumentIndexingJob) loadSegments(docs []document.Document) ([]store.Segment, error) {
	docstore := store.DatasetDocumentStore{
		Dataset:  j.Dataset,
		Document: j.Document,
		UserId:   j.UserId,
	}
	segments := docstore.DocumentNodeToSegment(docs)

	segmentsData, _ := json.Marshal(segments)

	client := callback.NewCallbackServiceClient(grpc.Connection)

	response, err := client.CreateDocumentSegments(context.Background(), &callback.CreateDocumentSegmentsRequest{
		DocumentId: j.Document.ID,
		UserId:     j.UserId,
		Segments:   string(segmentsData),
	})

	if err != nil || response.Status != define.ResponseStatusSuccess {
		return nil, fmt.Errorf("CreateDocumentSegments Error: %v", err)
	}

	response, err = client.UpdateDocumentStatus(context.Background(), &callback.UpdateDocumentStatusRequest{
		DocumentId: j.Document.ID,
		UserId:     j.UserId,
		Status:     document.IndexStatusIndexing,
	})

	if err != nil || response.Status != define.ResponseStatusSuccess {
		return nil, fmt.Errorf("UpdateDocumentStatus Error: %v", err)
	}

	var segmentsIds []string
	for _, seg := range segments {
		segmentsIds = append(segmentsIds, seg.IndexNodeId)
	}
	nodeIds, _ := json.Marshal(segmentsIds)

	response, err = client.UpdateDocumentSegmentsStatus(context.Background(), &callback.UpdateDocumentSegmentsStatusRequest{
		DocumentId: j.Document.ID,
		UserId:     j.UserId,
		Status:     document.IndexStatusIndexing,
		NodeIds:    string(nodeIds),
	})
	if err != nil || response.Status != define.ResponseStatusSuccess {
		return nil, fmt.Errorf("UpdateDocumentSegmentsStatus Error: %v", err)
	}

	return segments, nil
}

func (j *ListenDocumentIndexingJob) deal(indexProcessor index_processor.IndexProcessor, docs []document.Document) error {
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
	var tokenMu sync.Mutex
	var errMu sync.Mutex
	var processErr error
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
			client := callback.NewCallbackServiceClient(grpc.Connection)

			response, err := client.GetDatasetCollection(context.Background(), &callback.GetDatasetCollectionRequest{
				DatasetId: j.Dataset.ID,
			})

			if err != nil || response.Status != define.ResponseStatusSuccess {
				return fmt.Errorf("GetDataSetCollection Error: %v", err)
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

				t, err := j.processChunkDoc(indexProcessor, chunkDoc, entity)
				tokenMu.Lock()
				tokens += t
				tokenMu.Unlock()
				if err != nil {
					errMu.Lock()
					if processErr == nil {
						processErr = err
					}
					errMu.Unlock()
				}
			}(chunkDoc)
		}
	}

	wg.Wait()
	if processErr != nil {
		return processErr
	}

	if err := j.updateDocumentStatus(document.IndexStatusDone, cast.ToInt64(tokens)); err != nil {
		return err
	}
	return nil
}

func (j *ListenDocumentIndexingJob) processChunkDoc(
	indexProcessor index_processor.IndexProcessor, chunkDocs []document.Document, entity *model.Entity,
) (tokens int, processErr error) {
	tokens = 0

	if entity != nil {
		for _, doc := range chunkDocs {
			tokens += tokenizers.GetNumTokensByModel(entity.Model, doc.PageContent)
		}
	}

	err := indexProcessor.Load(j.Dataset, chunkDocs, map[string]interface{}{
		"embedder_callback_conn": grpc.Connection,
	})
	if err != nil {
		_ = j.updateDocumentSegmentsStatus(chunkDocs, document.IndexStatusFailed)
		return tokens, fmt.Errorf("ProcessChunkDoc Load Error: %v", err)
	}

	if err = j.updateDocumentSegmentsStatus(chunkDocs, document.IndexStatusDone); err != nil {
		return tokens, fmt.Errorf("UpdateDocumentSegmentsStatus Error: %v", err)
	}

	return tokens, nil
}

func (j *ListenDocumentIndexingJob) updateDocumentStatus(status string, tokens int64) error {
	client := callback.NewCallbackServiceClient(grpc.Connection)
	response, err := client.UpdateDocumentStatus(context.Background(), &callback.UpdateDocumentStatusRequest{
		DocumentId: j.Document.ID,
		UserId:     j.UserId,
		Status:     status,
		Tokens:     tokens,
	})
	if err != nil || response.Status != define.ResponseStatusSuccess {
		return fmt.Errorf("UpdateDocumentStatus Error: %v", err)
	}
	return nil
}

func (j *ListenDocumentIndexingJob) updateDocumentSegmentsStatus(chunkDocs []document.Document, status string) error {
	var documentIds []string
	for _, doc := range chunkDocs {
		documentIds = append(documentIds, doc.MetaData.DocumentId)
	}
	nodeIds, _ := json.Marshal(documentIds)

	client := callback.NewCallbackServiceClient(grpc.Connection)
	response, err := client.UpdateDocumentSegmentsStatus(context.Background(), &callback.UpdateDocumentSegmentsStatusRequest{
		DocumentId: j.Document.ID,
		UserId:     j.UserId,
		Status:     status,
		NodeIds:    string(nodeIds),
	})
	if err != nil || response.Status != define.ResponseStatusSuccess {
		return fmt.Errorf("UpdateDocumentSegmentsStatus Error: %v", err)
	}
	return nil
}
