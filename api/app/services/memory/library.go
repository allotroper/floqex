package memory

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/models/core_memory_library"
	"github.com/allotroper/floqex/api/app/models/core_memory_segment"
	datasetSvc "github.com/allotroper/floqex/api/app/services/dataset"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/document"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	deepmemory "github.com/allotroper/floqex/api/library/deepcore/memory"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/base/tokenizers"
	"github.com/allotroper/floqex/api/library/deepcore/store"

	"gorm.io/gorm"
)

func LikeEscape(s string) string {
	s = strings.ReplaceAll(s, `\\`, `\\\\`)
	s = strings.ReplaceAll(s, `%`, `\\%`)
	s = strings.ReplaceAll(s, `_`, `\\_`)
	return s
}

func normalizeLibraryScope(scope string) string {
	switch strings.TrimSpace(scope) {
	case deepmemory.LegacyScopeLongTerm, deepmemory.LegacyScopeShortTerm:
		return deepmemory.ScopeMemory
	default:
		return strings.TrimSpace(scope)
	}
}

func normalizeSource(sourceType, sourceID, defaultSourceID string) (string, string, error) {
	st := strings.TrimSpace(sourceType)
	sid := strings.TrimSpace(sourceID)
	if st == "" {
		st = deepmemory.SourceTypeConversation
	}
	if sid == "" && st == deepmemory.SourceTypeUser {
		sid = strings.TrimSpace(defaultSourceID)
	}
	if sid == "" {
		return "", "", fmt.Errorf("source_id is required")
	}
	return st, sid, nil
}

func findCompatibleLibraryTx(tx *gorm.DB, workspaceId, appId, scope, sourceType, sourceID string) (core_memory_library.CoreMemoryLibrary, error) {
	scope = normalizeLibraryScope(scope)
	var lib core_memory_library.CoreMemoryLibrary
	err := tx.Where(
		"workspace_id = ? AND app_id = ? AND scope = ? AND source_type = ? AND source_id = ?",
		workspaceId, appId, scope, sourceType, sourceID,
	).First(&lib).Error
	if err == nil {
		return lib, nil
	}
	if err != gorm.ErrRecordNotFound || scope != deepmemory.ScopeMemory {
		return lib, err
	}
	err = tx.Where(
		"workspace_id = ? AND app_id = ? AND scope IN ? AND source_type = ? AND source_id = ?",
		workspaceId, appId, []string{deepmemory.LegacyScopeShortTerm, deepmemory.LegacyScopeLongTerm}, sourceType, sourceID,
	).Order("updated_at DESC").First(&lib).Error
	return lib, err
}

func findCompatibleLibrary(ctx context.Context, workspaceId, appId, scope, sourceType, sourceID string) (core_memory_library.CoreMemoryLibrary, error) {
	return findCompatibleLibraryTx(database.DB.WithContext(ctx), workspaceId, appId, scope, sourceType, sourceID)
}

func syncLibraryRecordTx(tx *gorm.DB, lib *core_memory_library.CoreMemoryLibrary, scope, collectionName string) error {
	if lib == nil || lib.ID == "" {
		return nil
	}
	scope = normalizeLibraryScope(scope)
	updates := map[string]interface{}{}
	if scope != "" && strings.TrimSpace(lib.Scope) != scope {
		updates["scope"] = scope
		lib.Scope = scope
	}
	if strings.TrimSpace(lib.CollectionName) == "" {
		updates["collection_name"] = collectionName
		lib.CollectionName = collectionName
	}
	if len(updates) == 0 {
		return nil
	}
	return tx.Model(&core_memory_library.CoreMemoryLibrary{}).
		Where("id = ?", lib.ID).
		Updates(updates).Error
}

func syncLibraryRecord(ctx context.Context, lib *core_memory_library.CoreMemoryLibrary, scope, collectionName string) error {
	return syncLibraryRecordTx(database.DB.WithContext(ctx), lib, scope, collectionName)
}

func GetOrCreateLibrary(ctx context.Context, workspaceId, appId, defaultSourceID, scope, sourceType, sourceID string) (*core_memory_library.CoreMemoryLibrary, error) {
	scope = normalizeLibraryScope(scope)
	if scope == "" {
		scope = deepmemory.ScopeMemory
	}
	st, sid, err := normalizeSource(sourceType, sourceID, defaultSourceID)
	if err != nil {
		return nil, err
	}

	var lib core_memory_library.CoreMemoryLibrary
	collectionName := buildCollectionName(workspaceId, appId, scope, st, sid)
	err = database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		lib, err = findCompatibleLibraryTx(tx, workspaceId, appId, scope, st, sid)
		if err != nil && err != gorm.ErrRecordNotFound {
			return err
		}
		if lib.ID == "" {
			if err := tx.Where(
				"workspace_id = ? AND app_id = ? AND scope = ? AND source_type = ? AND source_id = ?",
				workspaceId, appId, scope, st, sid,
			).Attrs(core_memory_library.CoreMemoryLibrary{
				WorkspaceId:    workspaceId,
				AppId:          appId,
				Scope:          scope,
				SourceType:     st,
				SourceId:       sid,
				CollectionName: collectionName,
				Enable:         true,
			}).FirstOrCreate(&lib).Error; err != nil {
				return err
			}
		}
		return syncLibraryRecordTx(tx, &lib, scope, collectionName)
	})
	if err != nil {
		return nil, err
	}
	return &lib, nil
}

func normalizeMeta(meta SegmentMeta) SegmentMeta {
	out := meta
	if strings.TrimSpace(out.MemoryType) == "" {
		out.MemoryType = deepmemory.MemoryTypeShortTerm
	}
	if strings.TrimSpace(out.MemoryDate) == "" {
		out.MemoryDate = time.Now().Format("2006-01-02")
	}
	if out.Importance <= 0 {
		if out.IsSummary {
			out.Importance = 2
		} else {
			out.Importance = 1
		}
	}
	return out
}

func memoryDatasetFromLibrary(lib core_memory_library.CoreMemoryLibrary) store.Dataset {
	collectionName := strings.TrimSpace(lib.CollectionName)
	if collectionName == "" {
		collectionName = buildCollectionName(lib.WorkspaceId, lib.AppId, lib.Scope, lib.SourceType, lib.SourceId)
	}
	return store.Dataset{
		ID:             lib.ID,
		IndexingMethod: store.IndexingMethodExpensive,
		Collection:     store.Collection{Name: collectionName},
	}
}

// LibraryDatasetDescriptor 将记忆库映射为向量集合描述，供索引同步实现（如 app 层对接 dataset）使用。
func LibraryDatasetDescriptor(lib core_memory_library.CoreMemoryLibrary) store.Dataset {
	return memoryDatasetFromLibrary(lib)
}

func buildCollectionName(workspaceId, appId, scope, sourceType, sourceID string) string {
	scope = normalizeLibraryScope(scope)
	if scope == "" {
		scope = deepmemory.ScopeMemory
	}
	key := strings.Join([]string{
		strings.TrimSpace(workspaceId),
		strings.TrimSpace(appId),
		scope,
		strings.TrimSpace(sourceType),
		strings.TrimSpace(sourceID),
	}, ":")
	sum := sha1.Sum([]byte(key))
	return "memory_" + hex.EncodeToString(sum[:8])
}

func nextSegmentPositionTx(tx *gorm.DB, libraryID string, inputPos int) (int, error) {
	if inputPos > 0 {
		return inputPos, nil
	}
	var last core_memory_segment.CoreMemorySegment
	q := tx.Where("library_id = ?", libraryID).Order("position DESC")
	if err := q.First(&last).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return 1, nil
		}
		return 0, err
	}
	return last.Position + 1, nil
}

func deriveNextSegmentPosition(
	ctx context.Context,
	workspaceId, appId, scope, sourceType, sourceID string,
	inputPos int,
) (int, error) {
	if inputPos > 0 {
		return inputPos, nil
	}

	var maxPos int
	err := database.DB.WithContext(ctx).
		Model(&core_memory_library.CoreMemoryLibrary{}).
		Select("COALESCE(MAX(core_memory_segments.position), 0)").
		Joins("LEFT JOIN core_memory_segments ON core_memory_segments.library_id = core_memory_libraries.id").
		Where(
			"core_memory_libraries.workspace_id = ? AND core_memory_libraries.app_id = ? AND core_memory_libraries.scope = ? AND core_memory_libraries.source_type = ? AND core_memory_libraries.source_id = ?",
			workspaceId, appId, scope, sourceType, sourceID,
		).
		Scan(&maxPos).Error
	if err != nil {
		return 0, err
	}
	return maxPos + 1, nil
}

func strPtr(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	v := strings.TrimSpace(s)
	return &v
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

func memoryKeywordsListFromJSON(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 {
		return []string{}, nil
	}
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" {
		return []string{}, nil
	}

	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func memoryKeywordsJSONForStore(incoming json.RawMessage, fromRPC []string, isAutoKeyword bool) (json.RawMessage, error) {
	if isAutoKeyword {
		if len(fromRPC) == 0 {
			return json.RawMessage("[]"), nil
		}
		b, err := json.Marshal(fromRPC)
		if err != nil {
			return nil, err
		}
		return b, nil
	}

	var incomingList []string
	if len(incoming) > 0 && strings.TrimSpace(string(incoming)) != "" && string(incoming) != "null" {
		var err error
		incomingList, err = memoryKeywordsListFromJSON(incoming)
		if err != nil {
			return nil, err
		}
	}
	if len(incomingList) > 0 {
		b, err := json.Marshal(incomingList)
		if err != nil {
			return nil, err
		}
		return b, nil
	}
	if len(fromRPC) > 0 {
		b, err := json.Marshal(fromRPC)
		if err != nil {
			return nil, err
		}
		return b, nil
	}
	return json.RawMessage("[]"), nil
}

func AddSegment(
	ctx context.Context,
	workspaceId, appId, libraryID string,
	position int,
	segmentType, content string,
	indexNodeID, indexNodeHash *string,
	keywords json.RawMessage,
	isAutoKeyword bool,
	meta SegmentMeta,
) (*core_memory_segment.CoreMemorySegment, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, fmt.Errorf("content is required")
	}
	if len(keywords) == 0 {
		keywords = json.RawMessage("[]")
	}
	kwList, err := memoryKeywordsListFromJSON(keywords)
	if err != nil {
		return nil, err
	}

	var lib core_memory_library.CoreMemoryLibrary
	if err := database.DB.WithContext(ctx).
		Where("id = ? AND workspace_id = ? AND app_id = ?", libraryID, workspaceId, appId).
		First(&lib).Error; err != nil {
		return nil, fmt.Errorf("memory library not found: %w", err)
	}

	payload, err := datasetSvc.WriteSegment(
		ctx, workspaceId, appId, memoryDatasetFromLibrary(lib),
		content,
		datasetSvc.WriteSegmentOption{
			IndexNodeID:   derefString(indexNodeID),
			IndexNodeHash: derefString(indexNodeHash),
			Source:        lib.SourceId,
			StartIndex:    position,
			SegmentType:   strings.TrimSpace(segmentType),
			Keywords:      kwList,
			IsAutoKeyword: isAutoKeyword,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("write memory segment to vector store failed: %w", err)
	}

	kwForStore, err := memoryKeywordsJSONForStore(keywords, payload.Keywords, isAutoKeyword)
	if err != nil {
		return nil, err
	}

	meta = normalizeMeta(meta)

	var seg core_memory_segment.CoreMemorySegment
	err = database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		pos, err := nextSegmentPositionTx(tx, libraryID, position)
		if err != nil {
			return err
		}
		seg = core_memory_segment.CoreMemorySegment{
			WorkspaceId:   workspaceId,
			AppId:         appId,
			LibraryId:     libraryID,
			Position:      pos,
			Content:       content,
			SegmentType:   strings.TrimSpace(segmentType),
			MemoryType:    meta.MemoryType,
			IsSummary:     meta.IsSummary,
			MemoryDate:    meta.MemoryDate,
			Importance:    meta.Importance,
			WordCount:     utf8.RuneCountInString(content),
			Tokens:        tokenizers.GetNumTokens(content),
			Keywords:      kwForStore,
			IndexNodeId:   strPtr(payload.IndexNodeID),
			IndexNodeHash: strPtr(payload.IndexNodeHash),
			Enable:        true,
		}
		return tx.Create(&seg).Error
	})
	if err != nil {
		return nil, err
	}
	return &seg, nil
}

func AddSegmentWithLibrary(
	ctx context.Context,
	workspaceId, appId, defaultSourceID, scope, sourceType, sourceID string,
	position int,
	segmentType, content string,
	indexNodeID, indexNodeHash *string,
	keywords json.RawMessage,
	isAutoKeyword bool,
	meta SegmentMeta,
) (*core_memory_library.CoreMemoryLibrary, *core_memory_segment.CoreMemorySegment, error) {
	scope = normalizeLibraryScope(scope)
	if scope == "" {
		scope = deepmemory.ScopeMemory
	}
	st, sid, err := normalizeSource(sourceType, sourceID, defaultSourceID)
	if err != nil {
		return nil, nil, err
	}
	resolvedPosition, err := deriveNextSegmentPosition(ctx, workspaceId, appId, scope, st, sid, position)
	if err != nil {
		return nil, nil, err
	}

	lib, err := findCompatibleLibrary(ctx, workspaceId, appId, scope, st, sid)
	if err != nil && err != gorm.ErrRecordNotFound {
		return nil, nil, err
	}

	if lib.ID != "" {
		collectionName := buildCollectionName(workspaceId, appId, scope, st, sid)
		if err := syncLibraryRecord(ctx, &lib, scope, collectionName); err != nil {
			return nil, nil, err
		}
		seg, err := AddSegment(ctx, workspaceId, appId, lib.ID, resolvedPosition, segmentType, content, indexNodeID, indexNodeHash, keywords, isAutoKeyword, meta)
		if err != nil {
			return &lib, nil, err
		}
		return &lib, seg, nil
	}

	content = strings.TrimSpace(content)
	if content == "" {
		return nil, nil, fmt.Errorf("content is required")
	}
	if len(keywords) == 0 {
		keywords = json.RawMessage("[]")
	}
	kwList, err := memoryKeywordsListFromJSON(keywords)
	if err != nil {
		return nil, nil, err
	}
	collectionName := buildCollectionName(workspaceId, appId, scope, st, sid)
	payload, err := datasetSvc.WriteSegment(
		ctx,
		workspaceId,
		appId,
		store.Dataset{
			IndexingMethod: store.IndexingMethodExpensive,
			Collection:     store.Collection{Name: collectionName},
		},
		content,
		datasetSvc.WriteSegmentOption{
			IndexNodeID:   derefString(indexNodeID),
			IndexNodeHash: derefString(indexNodeHash),
			Source:        sid,
			StartIndex:    resolvedPosition,
			SegmentType:   strings.TrimSpace(segmentType),
			Keywords:      kwList,
			IsAutoKeyword: isAutoKeyword,
		},
	)
	if err != nil {
		return nil, nil, err
	}

	kwForStore, err := memoryKeywordsJSONForStore(keywords, payload.Keywords, isAutoKeyword)
	if err != nil {
		return nil, nil, err
	}

	meta = normalizeMeta(meta)
	var seg core_memory_segment.CoreMemorySegment
	err = database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where(
			"workspace_id = ? AND app_id = ? AND scope = ? AND source_type = ? AND source_id = ?",
			workspaceId, appId, scope, st, sid,
		).Attrs(core_memory_library.CoreMemoryLibrary{
			WorkspaceId:    workspaceId,
			AppId:          appId,
			Scope:          scope,
			SourceType:     st,
			SourceId:       sid,
			CollectionName: collectionName,
			Enable:         true,
		}).FirstOrCreate(&lib).Error; err != nil {
			return err
		}
		if err := syncLibraryRecordTx(tx, &lib, scope, collectionName); err != nil {
			return err
		}

		pos, err := nextSegmentPositionTx(tx, lib.ID, resolvedPosition)
		if err != nil {
			return err
		}
		seg = core_memory_segment.CoreMemorySegment{
			WorkspaceId:   workspaceId,
			AppId:         appId,
			LibraryId:     lib.ID,
			Position:      pos,
			Content:       content,
			SegmentType:   strings.TrimSpace(segmentType),
			MemoryType:    meta.MemoryType,
			IsSummary:     meta.IsSummary,
			MemoryDate:    meta.MemoryDate,
			Importance:    meta.Importance,
			WordCount:     utf8.RuneCountInString(content),
			Tokens:        tokenizers.GetNumTokens(content),
			Keywords:      kwForStore,
			IndexNodeId:   strPtr(payload.IndexNodeID),
			IndexNodeHash: strPtr(payload.IndexNodeHash),
			Enable:        true,
		}
		return tx.Create(&seg).Error
	})
	if err != nil {
		return nil, nil, err
	}
	return &lib, &seg, nil
}

func SearchContent(
	ctx context.Context,
	workspaceId, appId, scope, sourceType, sourceID, query string,
	retrievalMethod knowledge.RetrievalMethod,
	segmentType string,
) ([]document.Document, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("query is required")
	}
	if retrievalMethod.TopK <= 0 {
		retrievalMethod.TopK = 10
	}
	if retrievalMethod.TopK > 100 {
		retrievalMethod.TopK = 100
	}

	lib, err := findCompatibleLibrary(ctx, workspaceId, appId, scope, sourceType, sourceID)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return []document.Document{}, nil
		}
		return nil, err
	}
	if lib.ID == "" || !lib.Enable {
		return []document.Document{}, nil
	}

	collectionName := strings.TrimSpace(lib.CollectionName)
	if collectionName == "" {
		collectionName = buildCollectionName(
			lib.WorkspaceId,
			lib.AppId,
			lib.Scope,
			lib.SourceType,
			lib.SourceId,
		)
	}

	docs, err := datasetSvc.SearchMemorySegments(ctx, workspaceId, appId, collectionName, retrievalMethod, query, segmentType)
	if err != nil {
		return nil, err
	}
	return docs, nil
}

func DeleteAppMemoryVectorCollections(ctx context.Context, tx *gorm.DB, workspaceId, appId string) error {
	var libs []core_memory_library.CoreMemoryLibrary
	if err := tx.Where("workspace_id = ? AND app_id = ?", workspaceId, appId).Find(&libs).Error; err != nil {
		return err
	}
	for i := range libs {
		ds := memoryDatasetFromLibrary(libs[i])
		if err := datasetSvc.DeleteDatasetCollection(ctx, ds); err != nil {
			return err
		}
	}
	return nil
}
