package dataset

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/http/jobs/create_segment_index"
	"github.com/allotroper/floqex/api/app/http/jobs/disable_segment_index"
	"github.com/allotroper/floqex/api/app/http/jobs/update_segment_index"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/app/models/core_dataset_collection"
	"github.com/allotroper/floqex/api/app/models/core_dataset_document"
	"github.com/allotroper/floqex/api/app/models/core_dataset_document_segment"
	"github.com/allotroper/floqex/api/library/bus"
	"github.com/allotroper/floqex/api/library/cache"
	"github.com/allotroper/floqex/api/library/database"
	doc "github.com/allotroper/floqex/api/library/deepcore/document"
	"github.com/allotroper/floqex/api/library/deepcore/index_processor"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/base/tokenizers"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/hash"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/allotroper/floqex/api/library/paginator"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func normalizeStringSlice(v interface{}) ([]string, bool) {
	if s, ok := v.([]string); ok {
		return s, true
	}
	arr, ok := v.([]interface{})
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		str, ok := item.(string)
		if !ok {
			return nil, false
		}
		out = append(out, str)
	}
	return out, true
}

func applySegmentKeywords(segment *core_dataset_document_segment.CoreDatasetDocumentSegment, data map[string]interface{}) (changed bool, err error) {
	raw, ok := data["keywords"]
	if !ok {
		return false, nil
	}
	kw, ok := normalizeStringSlice(raw)
	if !ok {
		return false, nil
	}
	next, err := json.Marshal(kw)
	if err != nil {
		return false, err
	}
	if bytes.Equal(segment.Keywords, next) {
		return false, nil
	}
	segment.Keywords = next
	return true, nil
}

func GetSegment(documentId string, id string) (core_dataset_document_segment.CoreDatasetDocumentSegment, error) {
	if documentId == "" || id == "" {
		return core_dataset_document_segment.CoreDatasetDocumentSegment{}, exceptions.ErrInvalidArgument
	}

	return core_dataset_document_segment.GetMulti(map[string]interface{}{
		"id":          id,
		"document_id": documentId,
	}), nil
}

func UpdateSegment(segment core_dataset_document_segment.CoreDatasetDocumentSegment, document core_dataset_document.CoreDatasetDocument,
	dataset core_dataset.CoreDataset, data map[string]interface{}) error {
	if document.IndexStatus != doc.IndexStatusDone &&
		document.IndexStatus != doc.IndexStatusFailed &&
		document.IndexStatus != doc.IndexStatusCanceled {
		return exceptions.ErrCoreDatasetDocumentNotFound
	}

	if cache.Has(fmt.Sprintf(doc.SegmentIndexingCacheKeyPrefix, segment.IndexNodeId)) ||
		(segment.Status != doc.IndexStatusDone &&
			segment.Status != doc.IndexStatusFailed &&
			segment.Status != doc.IndexStatusCanceled) {
		return exceptions.ErrCoreDatasetSegmentNotReadyCantBeEdit
	}
	dispatcher := bus.Dispatcher{}

	var exists bool
	enable, exists := data["enable"].(bool)
	if exists {
		if segment.Enable != enable {
			if !enable {
				segment.Enable = enable
				segment.Save()

				cache.Set(fmt.Sprintf(doc.SegmentIndexingCacheKeyPrefix, segment.IndexNodeId), 1, 600*time.Second)
				dsPayload := store.Dataset{
					ID:              dataset.ID,
					IndexingMethod:  dataset.IndexingMethod,
					RetrievalMethod: *dataset.RetrievalMethodStruct,
					Provider:        dataset.Provider,
					Model:           *dataset.Model,
				}
				attachEmbeddingProviderRuntime(dataset.WorkspaceId, &dsPayload, dsPayload.RetrievalMethod)
				dispatcher.Dispatch(bus.NewJob(disable_segment_index.DisableSegmentIndicesJob{
					SegmentId: segment.ID,
					Segment:   segment.Segment,
					Dataset:   dsPayload,
					IndexType: index_processor.IndexTypeParagraph,
				}, true).OnQueue(disable_segment_index.DisableSegmentIndicesQueue))
				return nil
			}
		} else if !segment.Enable {
			return exceptions.ErrCoreDatasetSegmentNotReadyCantBeEdit
		}
	} else if !segment.Enable {
		return exceptions.ErrCoreDatasetSegmentNotReadyCantBeEdit
	}

	wordCountChange := segment.WordCount
	content, contentInData := data["content"].(string)
	if contentInData {
		segment.WordCount = utf8.RuneCountInString(content)
		wordCountChange = segment.WordCount - wordCountChange
	}

	keywordsChanged, err := applySegmentKeywords(&segment, data)
	if err != nil {
		logger.ErrorString("Dataset", "UpdateSegment", err.Error())
		return exceptions.ErrUnexcepted
	}

	contentChanged := contentInData && content != segment.Content

	var updated bool
	if !contentChanged {
		if segment.Enable != true {
			updated = true
		}

		segment.Enable = true

		err := database.DB.Transaction(func(tx *gorm.DB) error {
			if wordCountChange != 0 {
				wordCount := max(*document.WordCount+wordCountChange, 0)
				document.WordCount = &wordCount
				if err := tx.Save(&document).Error; err != nil {
					return err
				}
			}
			if err := tx.Save(&segment).Error; err != nil {
				return err
			}

			return nil
		})
		if err != nil {
			logger.ErrorString("Dataset", "UpdateSegment", err.Error())
			return exceptions.ErrUnexcepted
		}

	} else {
		segmentHash := hash.TextHash(content)
		tokens := 0
		if dataset.IndexingMethod == store.IndexingMethodExpensive {
			modelName := ""
			if dataset.Model != nil {
				modelName = *dataset.Model
			}
			tokens = tokenizers.GetNumTokensByModel(modelName, content)
		}

		segment.Content = content
		segment.IndexNodeHash = segmentHash
		segment.Tokens = tokens
		segment.Status = doc.IndexStatusWaiting
		segment.Enable = true
		segment.RunAt = nil
		segment.DoneAt = nil

		err := database.DB.Transaction(func(tx *gorm.DB) error {
			if wordCountChange != 0 {
				wordCount := max(*document.WordCount+wordCountChange, 0)
				document.WordCount = &wordCount
				if err := tx.Save(&document).Error; err != nil {
					return err
				}
			}
			if err := tx.Save(&segment).Error; err != nil {
				return err
			}

			return nil
		})
		if err != nil {
			logger.ErrorString("Dataset", "UpdateSegment", err.Error())
			return exceptions.ErrUnexcepted
		}

		updated = true
	}

	if keywordsChanged {
		updated = true
	}

	if updated {
		cache.Set(fmt.Sprintf(doc.SegmentIndexingCacheKeyPrefix, segment.IndexNodeId), 1, 600*time.Second)
		dsPayload := store.Dataset{
			ID:              dataset.ID,
			IndexingMethod:  dataset.IndexingMethod,
			RetrievalMethod: *dataset.RetrievalMethodStruct,
			Model:           *dataset.Model,
			Provider:        dataset.Provider,
		}
		attachEmbeddingProviderRuntime(dataset.WorkspaceId, &dsPayload, dsPayload.RetrievalMethod)
		dispatcher.Dispatch(bus.NewJob(update_segment_index.UpdateSegmentIndicesJob{
			Dataset:   dsPayload,
			Segment:   segment.Segment,
			SegmentId: segment.ID,
			IndexType: index_processor.IndexTypeParagraph,
		}, true).OnQueue(update_segment_index.UpdateSegmentIndicesQueue))
	}

	return nil
}

func SimplePageSegment(
	c *gin.Context,
	dataset core_dataset.CoreDataset,
	document core_dataset_document.CoreDatasetDocument,
	data map[string]interface{}) (segments []core_dataset_document_segment.CoreDatasetDocumentSegment, pager paginator.Paging, err error) {
	if dataset.ID == "" || document.ID == "" {
		return []core_dataset_document_segment.CoreDatasetDocumentSegment{}, paginator.Paging{}, exceptions.ErrInvalidArgument
	}
	data["dataset_id"] = dataset.ID
	data["document_id"] = document.ID
	segments, pager = core_dataset_document_segment.Paginate(c, 10, data)
	return
}

func DeleteSegment(segment core_dataset_document_segment.CoreDatasetDocumentSegment, document core_dataset_document.CoreDatasetDocument,
	dataset core_dataset.CoreDataset) error {

	if segment.DocumentId != document.ID || document.DatasetId != dataset.ID || segment.DatasetId != dataset.ID ||
		document.WorkspaceId != dataset.WorkspaceId || segment.WorkspaceId != dataset.WorkspaceId {
		return exceptions.ErrInvalidArgument
	}

	if cache.Has(fmt.Sprintf(doc.SegmentIndexingCacheKeyPrefix, segment.IndexNodeId)) ||
		(segment.Status != doc.IndexStatusDone &&
			segment.Status != doc.IndexStatusFailed &&
			segment.Status != doc.IndexStatusCanceled) {
		return exceptions.ErrCoreDatasetSegmentNotReadyCantBeEdit
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := recordContentDeletion(tx, dataset); err != nil {
			return err
		}
		if segment.WordCount != 0 {
			wordCount := *document.WordCount - segment.WordCount
			document.WordCount = &wordCount
			if err := tx.Save(&document).Error; err != nil {
				return err
			}
		}
		if err := tx.Delete(segment).Error; err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		logger.ErrorString("Dataset", "DeleteSegment", err.Error())
		return exceptions.ErrUnexcepted
	}

	if segment.Enable && segment.Status == doc.IndexStatusDone {
		dispatcher := bus.Dispatcher{}
		dsPayload := store.Dataset{
			ID:              dataset.ID,
			IndexingMethod:  dataset.IndexingMethod,
			RetrievalMethod: *dataset.RetrievalMethodStruct,
			Provider:        dataset.Provider,
			Model:           *dataset.Model,
		}
		attachEmbeddingProviderRuntime(dataset.WorkspaceId, &dsPayload, dsPayload.RetrievalMethod)
		dispatcher.Dispatch(bus.NewJob(disable_segment_index.DisableSegmentIndicesJob{
			SegmentId: segment.ID,
			Segment:   segment.Segment,
			Dataset:   dsPayload,
			IndexType: index_processor.IndexTypeParagraph,
		}, true).OnQueue(disable_segment_index.DisableSegmentIndicesQueue))
	}

	return nil
}

func CreateSegment(workspaceId string, userId string,
	dataset core_dataset.CoreDataset,
	document core_dataset_document.CoreDatasetDocument,
	content string, keywords *[]string) (segment core_dataset_document_segment.CoreDatasetDocumentSegment, err error) {

	if dataset.WorkspaceId != workspaceId ||
		document.DatasetId != dataset.ID ||
		content == "" {
		return core_dataset_document_segment.CoreDatasetDocumentSegment{}, exceptions.ErrInvalidArgument
	}

	var collection core_dataset_collection.CoreDatasetCollection
	if dataset.IndexingMethod == store.IndexingMethodExpensive {
		collection = core_dataset_collection.GetMulti(map[string]interface{}{"id": dataset.CollectionId})
		if collection.ID == "" {
			return core_dataset_document_segment.CoreDatasetDocumentSegment{}, exceptions.ErrCoreDatasetCollectionNotReady
		}
	}

	var keywordsData json.RawMessage
	if keywords != nil && len(*keywords) > 0 {
		keywordsData, _ = json.Marshal(keywords)
	} else {
		// 保证写入非 NULL，而是空数组，避免 NOT NULL 约束报错
		keywordsData = json.RawMessage("[]")
	}

	tokens := 0
	if dataset.IndexingMethod == store.IndexingMethodExpensive {
		modelName := ""
		if dataset.Model != nil {
			modelName = *dataset.Model
		}
		tokens = tokenizers.GetNumTokensByModel(modelName, content)
	}

	segment = core_dataset_document_segment.CoreDatasetDocumentSegment{
		Segment: store.Segment{
			WorkspaceId: workspaceId,
			UserId:      userId,
			DatasetId:   dataset.ID,
			DocumentId:  document.ID,

			Content:   content,
			Position:  GetSegmentPosition(document.ID),
			WordCount: utf8.RuneCountInString(content),
			Tokens:    tokens,

			Keywords:      keywordsData,
			IndexNodeId:   uuid.New().String(),
			IndexNodeHash: hash.TextHash(content),

			Enable: true,
		},

		Status: doc.IndexStatusWaiting,
	}

	if err := segment.Create().Error; err != nil {
		logger.ErrorString("CreateSegment", "Create", err.Error())
		return core_dataset_document_segment.CoreDatasetDocumentSegment{}, exceptions.ErrUnexcepted
	}

	if dataset.IndexingMethod == store.IndexingMethodExpensive {
		dispatcher := bus.Dispatcher{}
		dsPayload := store.Dataset{
			ID:              dataset.ID,
			IndexingMethod:  dataset.IndexingMethod,
			RetrievalMethod: *dataset.RetrievalMethodStruct,
			Provider:        dataset.Provider,
			Model:           *dataset.Model,
			Collection: store.Collection{
				Name: collection.Name,
			},
		}
		attachEmbeddingProviderRuntime(dataset.WorkspaceId, &dsPayload, dsPayload.RetrievalMethod)
		dispatcher.Dispatch(bus.NewJob(create_segment_index.CreateSegmentIndicesJob{
			Segment: segment.Segment,
			Dataset: dsPayload,
			Document: store.Document{
				ID: document.ID,
			},
			SegmentId: segment.ID,
			UserId:    userId,
		}, true).OnQueue(create_segment_index.CreateSegmentIndicesQueue))
	}

	return
}

// GetSegmentPosition 返回指定文档下分段的下一个 position（末尾追加）
func GetSegmentPosition(documentId string) int {
	if documentId == "" {
		return 1
	}

	var last core_dataset_document_segment.CoreDatasetDocumentSegment
	database.DB.
		Where("document_id = ?", documentId).
		Order("position DESC").
		First(&last)

	return last.Position + 1
}
