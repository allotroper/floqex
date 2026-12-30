package dataset

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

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
	"github.com/allotroper/floqex/api/library/deepcore/index_processor"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/allotroper/floqex/api/library/paginator"
	"github.com/allotroper/floqex/api/library/queue"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func CreateDocument(
	ctx context.Context, workspaceId, userId string, dataset core_dataset.CoreDataset,
	sourceType, sourceId string, rule core_dataset_process_rule.CoreDatasetProcessRule,
) (core_dataset_document.CoreDatasetDocument, error) {
	if dataset.DatasetType == core_dataset.DatasetTypeImage {
		return core_dataset_document.CoreDatasetDocument{}, exceptions.ErrInvalidArgument
	}
	if rule.ID == "" || rule.DatasetId != dataset.ID {
		return core_dataset_document.CoreDatasetDocument{}, exceptions.ErrCoreDatasetProcessRuleNotFound
	}
	return createDocument(ctx, workspaceId, userId, &dataset, sourceType, sourceId, store.ProcessRule{ID: rule.ID, Rule: rule.ProcessRule})
}

// A new dataset has no saved process rule yet. Appends always reference its existing rule.
func createDocument(
	ctx context.Context, workspaceId, userId string, dataset *core_dataset.CoreDataset,
	sourceType, sourceId string, rule store.ProcessRule,
) (doc core_dataset_document.CoreDatasetDocument, err error) {
	if dataset.ID == "" || dataset.WorkspaceId != workspaceId || dataset.IndexingMethod != store.IndexingMethodExpensive ||
		dataset.Model == nil || dataset.RetrievalMethod == nil {
		return doc, exceptions.ErrInvalidArgument
	}
	var retrievalMethod knowledge.RetrievalMethod
	if err := json.Unmarshal(*dataset.RetrievalMethod, &retrievalMethod); err != nil {
		return doc, exceptions.ErrInvalidArgument
	}
	if err := normalizeProcessRule(&rule.Rule); err != nil {
		return doc, err
	}

	file, err := PrepareUpload(ctx, workspaceId, userId, sourceType, sourceId)
	if err != nil {
		return doc, err
	}
	if queue.Connector == nil || queue.Connector.Driver == nil {
		return doc, errors.New("索引队列不可用，请稍后重试")
	}
	// Persist the dataset, rule and document before publishing. A fast worker
	// may call back as soon as the message is visible.
	sourceInfo, _ := json.Marshal(knowledge.DocumentSourceInfo{UploadStorageId: sourceId})
	doc = core_dataset_document.CoreDatasetDocument{
		BaseModel:   models.BaseModel{ID: snowflake.GetStringID()},
		WorkspaceId: workspaceId,
		UserId:      userId,
		DatasetId:   dataset.ID,
		Position:    1,
		SourceType:  sourceType,
		SourceInfo:  sourceInfo,
		Name:        file.Name,
		IndexStatus: document.IndexStatusWaiting,
		Enable:      true,
		Batch:       snowflake.GetStringID(),
	}
	err = database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// An owner may archive or rename the source while Docling is running.
		var original upload_storage.UploadStorage
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "name").
			Where("id = ? AND workspace_id = ? AND user_id = ? AND type = ? AND archived_at IS NULL AND hash <> ''",
				sourceId, workspaceId, userId, "datasets").Take(&original).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return exceptions.ErrCoreUploadStorageNotReady
		}
		if err != nil {
			return err
		}
		file.Name, doc.Name = original.Name, original.Name
		if rule.ID == "" {
			dataset.Name = file.Name
			if err := tx.Create(dataset).Error; err != nil {
				return err
			}
			saved := core_dataset_process_rule.CoreDatasetProcessRule{
				UserId: userId, DatasetId: dataset.ID, Mode: rule.Rule.Mode, ProcessRule: rule.Rule,
			}
			if err := tx.Create(&saved).Error; err != nil {
				return err
			}
			rule.ID = saved.ID
		} else {
			// Conversion can take a while. Recheck the parent and serialize new positions.
			var parent core_dataset.CoreDataset
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
				Where("id = ? AND workspace_id = ?", dataset.ID, workspaceId).First(&parent).Error; err != nil {
				return err
			}
			if err := tx.Model(&core_dataset_document.CoreDatasetDocument{}).Where("dataset_id = ?", dataset.ID).
				Select("COALESCE(MAX(position), 0) + 1").Scan(&doc.Position).Error; err != nil {
				return err
			}
		}
		doc.ProcessRuleId = rule.ID
		return tx.Create(&doc).Error
	})
	if errors.Is(err, exceptions.ErrCoreUploadStorageNotReady) {
		return core_dataset_document.CoreDatasetDocument{}, err
	}
	if err != nil {
		return core_dataset_document.CoreDatasetDocument{}, exceptions.ErrUnexcepted
	}

	dispatcher := bus.Dispatcher{}
	dsPayload := store.Dataset{
		ID:              dataset.ID,
		IndexingMethod:  dataset.IndexingMethod,
		RetrievalMethod: retrievalMethod,
		Model:           *dataset.Model,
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
			ProcessRule: rule,
			UploadFile:  file,
		},
		Dataset:     dsPayload,
		WorkSpaceId: workspaceId,
		UserId:      userId,
	}, true).OnQueue(listen_document_indexing.ListenDocumentIndexingJobQueue).SetCorrelationId(doc.Batch))
	if batch == "" {
		result := database.DB.Model(&doc).Where("index_status = ?", document.IndexStatusWaiting).UpdateColumn("index_status", document.IndexStatusFailed)
		if result.Error != nil || result.RowsAffected != 1 {
			return doc, exceptions.ErrUnexcepted
		}
		doc.IndexStatus = document.IndexStatusFailed
		return doc, errors.New("文档已保存，但索引任务派发失败")
	}

	return doc, nil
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
	if doc.ID == "" || dataset.ID == "" || doc.DatasetId != dataset.ID || doc.WorkspaceId != dataset.WorkspaceId {
		return exceptions.ErrInvalidArgument
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		var segments []core_dataset_document_segment.CoreDatasetDocumentSegment
		if err := tx.Where("document_id = ?", doc.ID).Find(&segments).Error; err != nil {
			return exceptions.ErrUnexcepted
		}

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

		if err := recordContentDeletion(tx, dataset); err != nil {
			return err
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
