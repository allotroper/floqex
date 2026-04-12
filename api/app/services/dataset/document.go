package dataset

import (
	"encoding/json"
	"fmt"
	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/http/jobs/add_document_index"
	"github.com/allotroper/floqex/api/app/http/jobs/delete_document_index"
	"github.com/allotroper/floqex/api/app/http/jobs/listen_document_indexing"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/app/models/core_dataset_document"
	"github.com/allotroper/floqex/api/app/models/core_dataset_document_segment"
	"github.com/allotroper/floqex/api/app/models/core_dataset_process_rule"
	"github.com/allotroper/floqex/api/app/models/upload_storage"
	"github.com/allotroper/floqex/api/library/bus"
	"github.com/allotroper/floqex/api/library/cache"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/document"
	"github.com/allotroper/floqex/api/library/deepcore/extractor"
	"github.com/allotroper/floqex/api/library/deepcore/index_processor"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/allotroper/floqex/api/library/paginator"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"time"
)

func CreateDocument(
	workspaceId string, userId string,
	dataset core_dataset.CoreDataset,
	sourceType string, sourceId string,
	indexingMethod string, model string,
	storeProcessRule store.ProcessRule,
	retrievalMethod knowledge.RetrievalMethod,
) (
	doc core_dataset_document.CoreDatasetDocument,
	err error,
) {
	if dataset.Source == "" {
		dataset.Source = sourceType
	}

	if indexingMethod == "" {
		indexingMethod = store.IndexingMethodExpensive
	}

	if dataset.IndexingMethod == "" {
		dataset.IndexingMethod = indexingMethod
	}

	if dataset.IndexingMethod != store.IndexingMethodExpensive {
		return
	}

	if dataset.Model == nil {
		dataset.Model = &model
	}

	if dataset.RetrievalMethod != nil {
		err = json.Unmarshal(*dataset.RetrievalMethod, &retrievalMethod)
		if err != nil {
			return core_dataset_document.CoreDatasetDocument{}, err
		}
	}

	processRule := storeProcessRule.Rule
	if processRule.Mode == knowledge.ModeAutomatic {
		processRule.Rules = knowledge.AutomaticRules()
	} else if processRule.Mode != knowledge.ModeHierarchical && processRule.Mode != knowledge.ModeManual {
		err = exceptions.ErrInvalidArgument
	}

	if err != nil {
		return core_dataset_document.CoreDatasetDocument{}, err
	}

	if storeProcessRule.ID == "" {
		datasetProcessRule := core_dataset_process_rule.CoreDatasetProcessRule{
			BaseModel: models.BaseModel{
				ID: snowflake.GetStringID(),
			},
			UserId:      userId,
			DatasetId:   dataset.ID,
			Mode:        processRule.Mode,
			ProcessRule: processRule,
		}
		datasetProcessRule.Create()
		storeProcessRule.ID = datasetProcessRule.ID
	}

	var f upload_storage.UploadStorage
	if sourceType == extractor.StorageUploadStorage {
		f = upload_storage.Get(sourceId)
		if f.ID == "" || *f.Hash == "" || f.FileSize == 0 {
			return core_dataset_document.CoreDatasetDocument{}, exceptions.ErrCoreUploadStorageNotReady
		}
		position := GetDocumentPosition(dataset.ID)
		sourceInfo := knowledge.DocumentSourceInfo{
			UploadStorageId: sourceId,
		}
		sourceInfoBytes, _ := json.Marshal(sourceInfo)

		doc = core_dataset_document.CoreDatasetDocument{
			BaseModel: models.BaseModel{
				ID: snowflake.GetStringID(),
			},
			WorkspaceId:   workspaceId,
			UserId:        userId,
			DatasetId:     dataset.ID,
			Position:      position,
			SourceType:    sourceType,
			SourceInfo:    json.RawMessage(sourceInfoBytes),
			ProcessRuleId: storeProcessRule.ID,
			Name:          f.Name,
			IndexStatus:   document.IndexStatusWaiting,
			Enable:        true,
		}
		doc.Create()
	}

	dispatcher := bus.Dispatcher{}
	dsPayload := store.Dataset{
		ID:              dataset.ID,
		IndexingMethod:  indexingMethod,
		RetrievalMethod: retrievalMethod,
		Model:           model,
		Provider:        dataset.Provider,
	}
	attachEmbeddingProviderRuntime(workspaceId, &dsPayload, dsPayload.RetrievalMethod)
	batch := dispatcher.Dispatch(bus.NewJob(listen_document_indexing.ListenDocumentIndexingJob{
		Document: store.Document{
			ID: doc.ID,
			DataSource: knowledge.DataSource{
				SourceType: sourceType,
				SourceId:   sourceId,
			},
			ProcessRule: store.ProcessRule{
				ID:   storeProcessRule.ID,
				Rule: processRule,
			},
			UploadFile: f.UploadFile,
		},
		Dataset:     dsPayload,
		WorkSpaceId: workspaceId,
		UserId:      userId,
	}, true).OnQueue(listen_document_indexing.ListenDocumentIndexingJobQueue))

	doc.Batch = batch
	doc.Save()

	return doc, nil
}

func GetDocumentPosition(datasetId string) int {
	return core_dataset_document.GetLastPositionBy("dataset_id", datasetId).Position + 1
}

func GetDocument(datasetId string, documentId string) (core_dataset_document.CoreDatasetDocument, error) {
	if datasetId == "" || documentId == "" {
		return core_dataset_document.CoreDatasetDocument{}, exceptions.ErrInvalidArgument
	}

	return core_dataset_document.GetMulti(map[string]interface{}{
		"id":         documentId,
		"dataset_id": datasetId,
	}), nil
}

func SimplePageDocument(c *gin.Context, dataset core_dataset.CoreDataset, data map[string]interface{}) (datasets []core_dataset_document.CoreDatasetDocument, pager paginator.Paging, err error) {
	if dataset.ID == "" {
		return []core_dataset_document.CoreDatasetDocument{}, paginator.Paging{}, exceptions.ErrInvalidArgument
	}

	data["dataset_id"] = dataset.ID
	datasets, pager = core_dataset_document.Paginate(c, 10, data)
	return
}

func UpdateDocumentName(document core_dataset_document.CoreDatasetDocument, dataset core_dataset.CoreDataset, name string) error {
	if name == "" || document.ID == "" || dataset.ID == "" {
		return exceptions.ErrInvalidArgument
	}

	if err := database.DB.Model(&document).Update("name", name).Error; err != nil {
		logger.ErrorString("UpdateDocumentName", "Update", err.Error())
		return exceptions.ErrUnexcepted
	}

	return nil
}

func UpdateDocumentStatus(doc core_dataset_document.CoreDatasetDocument, dataset core_dataset.CoreDataset, enable bool) error {
	if doc.ID == "" || dataset.ID == "" {
		return exceptions.ErrInvalidArgument
	}

	if doc.Enable == enable {
		return nil
	}

	if cache.Has(fmt.Sprintf(document.DocumentIndexingCacheKeyPrefix, doc.ID)) ||
		doc.IndexStatus == document.IndexStatusWaiting ||
		doc.IndexStatus == document.IndexStatusParsing ||
		doc.IndexStatus == document.IndexStatusIndexing {
		return exceptions.ErrCoreDatasetSegmentNotReady
	}

	segments := core_dataset_document_segment.AllMulti(map[string]interface{}{
		"document_id": doc.ID,
	})

	segmentIds := []string{}
	storeSegments := []struct {
		SegmentId string        `json:"segment_id"`
		Segment   store.Segment `json:"segment"`
	}{}
	for _, segment := range segments {
		if segment.Status == document.IndexStatusWaiting ||
			segment.Status == document.IndexStatusParsing ||
			segment.Status == document.IndexStatusIndexing {
			return exceptions.ErrCoreDatasetSegmentNotReady
		}

		var valid bool
		if enable {
			valid = segment.Status == document.IndexStatusDone || segment.Status == document.IndexStatusCanceled
		} else {
			valid = segment.Status == document.IndexStatusDone
		}

		if valid {
			storeSegments = append(storeSegments, struct {
				SegmentId string        `json:"segment_id"`
				Segment   store.Segment `json:"segment"`
			}{
				SegmentId: segment.ID,
				Segment:   segment.Segment,
			})
			segmentIds = append(segmentIds, segment.ID)
		}
	}

	var batch string
	dispatcher := bus.Dispatcher{}
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if enable {
			doc.Enable = true
			doc.IndexStatus = document.IndexStatusWaiting
			doc.ProcessRunAt = nil
			doc.ProcessDoneAt = nil
			if err := tx.Save(&doc).Error; err != nil {
				logger.ErrorString("UpdateDocumentStatus", "Document Save", err.Error())
				return exceptions.ErrUnexcepted
			}

			if err := tx.Model(&core_dataset_document_segment.CoreDatasetDocumentSegment{}).
				Where("id in ?", segmentIds).
				Update("enable", true).Error; err != nil {
				logger.ErrorString("UpdateDocumentStatus", "Segment Update", err.Error())
				return exceptions.ErrUnexcepted
			}

			cache.Set(fmt.Sprintf(document.DocumentIndexingCacheKeyPrefix, doc.ID), 1, 600*time.Second)
			dsPayload := store.Dataset{
				ID:              dataset.ID,
				IndexingMethod:  dataset.IndexingMethod,
				RetrievalMethod: *dataset.RetrievalMethodStruct,
				Model:           *dataset.Model,
				Provider:        dataset.Provider,
			}
			attachEmbeddingProviderRuntime(dataset.WorkspaceId, &dsPayload, dsPayload.RetrievalMethod)
			batch = dispatcher.Dispatch(bus.NewJob(add_document_index.AddDocumentIndicesJob{
				Document: store.Document{
					ID: doc.ID,
				},
				Dataset:   dsPayload,
				Segments:  storeSegments,
				UserId:    doc.UserId,
				IndexType: index_processor.IndexTypeParagraph,
			}, true).OnQueue(add_document_index.AddDocumentIndicesQueue))
		} else {
			doc.Enable = false
			if err := tx.Save(&doc).Error; err != nil {
				logger.ErrorString("UpdateDocumentStatus", "Save", err.Error())
				return exceptions.ErrUnexcepted
			}

			if err := tx.Model(&core_dataset_document_segment.CoreDatasetDocumentSegment{}).
				Where("id in ?", segmentIds).
				Update("enable", false).Error; err != nil {
				logger.ErrorString("UpdateDocumentStatus", "Segment Update", err.Error())
				return exceptions.ErrUnexcepted
			}

			cache.Set(fmt.Sprintf(document.DocumentIndexingCacheKeyPrefix, doc.ID), 1, 600*time.Second)
			dsPayload := store.Dataset{
				ID:              dataset.ID,
				IndexingMethod:  dataset.IndexingMethod,
				RetrievalMethod: *dataset.RetrievalMethodStruct,
				Model:           *dataset.Model,
				Provider:        dataset.Provider,
			}
			attachEmbeddingProviderRuntime(dataset.WorkspaceId, &dsPayload, dsPayload.RetrievalMethod)
			batch = dispatcher.Dispatch(bus.NewJob(delete_document_index.DeleteDocumentIndicesJob{
				Document: store.Document{
					ID: doc.ID,
				},
				Dataset:   dsPayload,
				Segments:  storeSegments,
				IndexType: index_processor.IndexTypeParagraph,
				Callback:  true,
			}, true).OnQueue(delete_document_index.DeleteDocumentIndicesQueue))
		}

		doc.Batch = batch
		if err := tx.Save(&doc).Error; err != nil {
			logger.ErrorString("UpdateDocumentStatus", "Save", err.Error())
			return exceptions.ErrUnexcepted
		}

		return nil
	})

	return err
}

func DeleteDocument(doc core_dataset_document.CoreDatasetDocument, dataset core_dataset.CoreDataset) error {
	if doc.ID == "" || dataset.ID == "" {
		return exceptions.ErrInvalidArgument
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		segments := core_dataset_document_segment.AllMulti(map[string]interface{}{
			"document_id": doc.ID,
		})

		storeSegments := []struct {
			SegmentId string        `json:"segment_id"`
			Segment   store.Segment `json:"segment"`
		}{}

		for _, segment := range segments {
			if segment.Status == document.IndexStatusWaiting ||
				segment.Status == document.IndexStatusParsing ||
				segment.Status == document.IndexStatusIndexing {
				return exceptions.ErrCoreDatasetSegmentNotReady
			}

			if segment.Status == document.IndexStatusDone {
				storeSegments = append(storeSegments, struct {
					SegmentId string        `json:"segment_id"`
					Segment   store.Segment `json:"segment"`
				}{
					SegmentId: segment.ID,
					Segment:   segment.Segment,
				})
			}
		}

		if doc.Enable {
			dispatcher := bus.Dispatcher{}
			dsPayload := store.Dataset{
				ID:              dataset.ID,
				IndexingMethod:  dataset.IndexingMethod,
				RetrievalMethod: *dataset.RetrievalMethodStruct,
				Model:           *dataset.Model,
				Provider:        dataset.Provider,
			}
			attachEmbeddingProviderRuntime(dataset.WorkspaceId, &dsPayload, dsPayload.RetrievalMethod)
			dispatcher.Dispatch(bus.NewJob(delete_document_index.DeleteDocumentIndicesJob{
				Document: store.Document{
					ID: doc.ID,
				},
				Dataset:   dsPayload,
				Segments:  storeSegments,
				IndexType: index_processor.IndexTypeParagraph,
				Callback:  false,
			}, true).OnQueue(delete_document_index.DeleteDocumentIndicesQueue))
		}

		if err := tx.Delete(&doc).Error; err != nil {
			logger.ErrorString("DeleteDocument", "Delete", err.Error())
			return exceptions.ErrUnexcepted
		}
		if err := tx.Where("document_id = ?", doc.ID).
			Delete(&core_dataset_document_segment.CoreDatasetDocumentSegment{}).Error; err != nil {
			logger.ErrorString("DeleteDocument", "Delete Segment", err.Error())
			return exceptions.ErrUnexcepted
		}

		return nil
	})

	return err
}
