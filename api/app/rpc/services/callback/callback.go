package callback

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_cache_embedding"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/app/models/core_dataset_collection"
	"github.com/allotroper/floqex/api/app/models/core_dataset_document"
	"github.com/allotroper/floqex/api/app/models/core_dataset_document_segment"
	"github.com/allotroper/floqex/api/app/rpc/pb/server/callback"
	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/cache"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/document"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Service struct {
	callback.UnimplementedCallbackServiceServer
}

var _ callback.CallbackServiceServer = (*Service)(nil)

func (s *Service) GetDatasetCollection(ctx context.Context, req *callback.GetDatasetCollectionRequest) (resp *callback.CommonResponse, err error) {
	if req.DatasetId == "" {
		return Error(exceptions.ErrInvalidArgument)
	}

	dataset := core_dataset.GetMulti(map[string]interface{}{"id": req.DatasetId})
	if dataset.ID == "" {
		return Error(exceptions.ErrCoreDatasetNotFound)
	}

	var collection core_dataset_collection.CoreDatasetCollection
	if dataset.CollectionId != nil && *dataset.CollectionId != "" {
		collection = core_dataset_collection.GetMulti(map[string]interface{}{"id": dataset.CollectionId})
	}
	if collection.ID == "" {
		err = database.DB.Transaction(func(tx *gorm.DB) error {
			collection = core_dataset_collection.CoreDatasetCollection{
				BaseModel: models.BaseModel{
					ID: snowflake.GetStringID(),
				},
				Model:    *dataset.Model,
				Provider: dataset.Provider,
				Type:     store.CollectionTypeDataset,
				Name:     core_dataset_collection.GenerateCollectionName(dataset.ID),
			}

			if e := tx.Create(&collection).Error; e != nil {
				return e
			}

			dataset.CollectionId = &collection.ID
			if e := tx.Save(&dataset).Error; e != nil {
				return e
			}

			return nil
		})
		if err != nil {
			return Error(err)
		}

	}

	return Data(collection.Name)
}

// Re-enabling a document queues indexing before its transaction commits.
// Lock the document before checking the status so callbacks see that update.
func withIndexingDocument(ctx context.Context, id, userID string, apply func(*gorm.DB, *core_dataset_document.CoreDatasetDocument) error) error {
	if id == "" || userID == "" {
		return exceptions.ErrInvalidArgument
	}
	err := database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var doc core_dataset_document.CoreDatasetDocument
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND user_id = ?", id, userID).First(&doc).Error; err != nil {
			return err
		}
		return apply(tx, &doc)
	})
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return exceptions.ErrCoreDatasetDocumentNotFound
	case err == nil, errors.Is(err, exceptions.ErrInvalidArgument), errors.Is(err, exceptions.ErrCoreDatasetDocumentNotReady):
		return err
	default:
		return exceptions.ErrUnexcepted
	}
}

func (s *Service) UpdateDocumentStatus(ctx context.Context, req *callback.UpdateDocumentStatusRequest) (*callback.CommonResponse, error) {
	var release bool
	err := withIndexingDocument(ctx, req.GetDocumentId(), req.GetUserId(), func(tx *gorm.DB, doc *core_dataset_document.CoreDatasetDocument) error {
		terminal := req.Status == document.IndexStatusDone || req.Status == document.IndexStatusFailed
		if terminal && doc.IndexStatus == req.Status {
			return nil
		}
		now := app.TimeNow()
		updates := map[string]any{"index_status": req.Status}
		switch req.Status {
		case document.IndexStatusParsing:
			if doc.IndexStatus != document.IndexStatusWaiting {
				return exceptions.ErrCoreDatasetDocumentNotReady
			}
			updates["process_run_at"] = now
		case document.IndexStatusIndexing:
			if doc.IndexStatus != document.IndexStatusParsing || doc.WordCount == nil || *doc.WordCount <= 0 {
				return exceptions.ErrCoreDatasetDocumentNotReady
			}
		case document.IndexStatusDone:
			if doc.IndexStatus != document.IndexStatusIndexing || doc.ProcessRunAt == nil {
				return exceptions.ErrCoreDatasetDocumentNotReady
			}
			updates["tokens"] = req.Tokens
			updates["indexing_latency"] = now.Sub(*doc.ProcessRunAt).Seconds()
			updates["process_done_at"] = now
		case document.IndexStatusFailed:
			if doc.IndexStatus != document.IndexStatusParsing && doc.IndexStatus != document.IndexStatusIndexing {
				return exceptions.ErrCoreDatasetDocumentNotReady
			}
			updates["process_done_at"] = now
		default:
			return exceptions.ErrInvalidArgument
		}

		result := tx.Model(doc).Where("index_status = ?", doc.IndexStatus).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return exceptions.ErrCoreDatasetDocumentNotReady
		}
		release = terminal
		return nil
	})
	if err != nil {
		return Error(err)
	}
	if release {
		cache.Forget(fmt.Sprintf(document.DocumentIndexingCacheKeyPrefix, req.DocumentId))
	}
	return Success()
}

func (s *Service) CreateDocumentSegments(ctx context.Context, req *callback.CreateDocumentSegmentsRequest) (*callback.CommonResponse, error) {
	var segs []store.Segment
	if err := json.Unmarshal([]byte(req.GetSegments()), &segs); err != nil || len(segs) == 0 {
		return Error(exceptions.ErrInvalidArgument)
	}
	wordsCount := 0
	for i := range segs {
		seg := &segs[i]
		if strings.TrimSpace(seg.Content) == "" || seg.IndexNodeId == "" ||
			seg.DocumentId != req.DocumentId || seg.UserId != req.UserId {
			return Error(exceptions.ErrInvalidArgument)
		}
		seg.WordCount = utf8.RuneCountInString(seg.Content)
		wordsCount += seg.WordCount
	}

	err := withIndexingDocument(ctx, req.DocumentId, req.UserId, func(tx *gorm.DB, doc *core_dataset_document.CoreDatasetDocument) error {
		// The first successful segment batch sets word_count. Roll it back with the inserts.
		result := tx.Model(doc).Where("index_status = ? AND word_count IS NULL", document.IndexStatusParsing).
			Update("word_count", wordsCount)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return exceptions.ErrCoreDatasetDocumentNotReady
		}

		for _, seg := range segs {
			if seg.DatasetId != doc.DatasetId {
				return exceptions.ErrInvalidArgument
			}
			if seg.Keywords == nil {
				seg.Keywords = json.RawMessage("[]")
			}
			seg.WorkspaceId = doc.WorkspaceId
			seg.Enable = false
			segment := core_dataset_document_segment.CoreDatasetDocumentSegment{
				BaseModel: models.BaseModel{ID: snowflake.GetStringID()},
				Segment:   seg,
				Status:    document.IndexStatusWaiting,
			}
			result := tx.Create(&segment)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return exceptions.ErrUnexcepted
			}
		}
		return nil
	})
	if err != nil {
		return Error(err)
	}
	return Success()
}

func (s *Service) UpdateDocumentSegmentsStatus(ctx context.Context, req *callback.UpdateDocumentSegmentsStatusRequest) (resp *callback.CommonResponse, err error) {
	doc := core_dataset_document.GetMulti(map[string]interface{}{"id": req.DocumentId})
	if doc.ID == "" {
		return Error(exceptions.ErrCoreDatasetDocumentNotFound)
	}

	var nodeIds []string
	err = json.Unmarshal([]byte(req.NodeIds), &nodeIds)
	if err != nil {
		return Error(err)
	}

	var updated map[string]interface{}
	switch req.Status {
	case document.IndexStatusIndexing:
		updated = map[string]interface{}{
			"status": document.IndexStatusIndexing,
			"run_at": app.TimeNow(),
		}
	case document.IndexStatusDone:
		updated = map[string]interface{}{
			"status":  document.IndexStatusDone,
			"enable":  true,
			"done_at": app.TimeNow(),
		}
	case document.IndexStatusFailed:
		updated = map[string]interface{}{
			"status": document.IndexStatusFailed,
			"enable": false,
		}
	case document.IndexStatusCanceled:
		updated = map[string]interface{}{
			"status": document.IndexStatusCanceled,
			"enable": false,
		}
	}

	if (req.Status == document.IndexStatusDone ||
		req.Status == document.IndexStatusFailed ||
		req.Status == document.IndexStatusCanceled) &&
		len(nodeIds) == 1 {
		cache.Forget(fmt.Sprintf(document.SegmentIndexingCacheKeyPrefix, nodeIds[0]))
	} else {
		cache.Forget(fmt.Sprintf(document.DocumentIndexingCacheKeyPrefix, req.DocumentId))
	}

	if err = core_dataset_document_segment.Update(map[string]interface{}{
		"document_id":   req.DocumentId,
		"index_node_id": nodeIds,
	}, updated).Error; err != nil {
		return Error(err)
	}

	return Success()
}

func (s *Service) GetTextCacheEmbedding(ctx context.Context, req *callback.GetTextCacheEmbeddingRequest) (resp *callback.CommonResponse, err error) {
	if req.Model == "" || req.Provider == "" || req.Hash == "" {
		return Error(exceptions.ErrInvalidArgument)
	}

	embedding := core_cache_embedding.GetMulti(map[string]interface{}{"hash": req.Hash, "model": req.Model, "provider": req.Provider})

	return Data(map[string]string{
		"embedding": embedding.Embedding,
	})
}

func (s *Service) SaveTextCacheEmbeddings(ctx context.Context, req *callback.SaveTextCacheEmbeddingsRequest) (resp *callback.CommonResponse, err error) {
	if req.EmbedSaveIndices == "" || req.Model == "" || req.Provider == "" {
		return Error(exceptions.ErrInvalidArgument)
	}

	var indices map[string][]float32
	err = json.Unmarshal([]byte(req.EmbedSaveIndices), &indices)
	if err != nil {
		return Error(err)
	}

	err = database.DB.Transaction(func(tx *gorm.DB) error {
		for h, f := range indices {
			fData, _ := json.Marshal(f)
			embedding := core_cache_embedding.CoreCacheEmbedding{
				Hash:      h,
				Embedding: string(fData),
				Provider:  req.Provider,
				Model:     req.Model,
			}

			if e := tx.Create(&embedding).Error; e != nil {
				return e
			}
		}

		return nil
	})

	if err != nil {
		return Error(err)
	}

	return Success()
}
