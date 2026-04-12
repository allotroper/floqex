package memory

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/core_memory_library"
	"github.com/allotroper/floqex/api/app/models/core_memory_segment"
	"github.com/allotroper/floqex/api/library/database"
	deepmemory "github.com/allotroper/floqex/api/library/deepcore/memory"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/base/tokenizers"

	"gorm.io/gorm"
)

func normalizeManualSegmentTypes(segmentType, memoryType string) (string, string, error) {
	st := strings.TrimSpace(segmentType)
	if st == "" {
		st = deepmemory.SegmentTypeShortLean
	}
	switch st {
	case deepmemory.SegmentTypeShortLean, deepmemory.SegmentTypeShortStructured, deepmemory.SegmentTypeLongFact:
	default:
		return "", "", exceptions.ErrInvalidArgument
	}
	mt := strings.TrimSpace(memoryType)
	if mt == "" {
		mt = deepmemory.MemoryTypeShortTerm
	}
	switch mt {
	case deepmemory.MemoryTypeShortTerm, deepmemory.MemoryTypeLongTerm:
	default:
		return "", "", exceptions.ErrInvalidArgument
	}
	return st, mt, nil
}

func CreateManualLibrarySegment(
	ctx context.Context,
	workspaceId, appId, libraryId, segmentType, memoryType, content string,
	keywords []string,
) (*core_memory_segment.CoreMemorySegment, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, exceptions.ErrInvalidArgument
	}
	st, mt, err := normalizeManualSegmentTypes(segmentType, memoryType)
	if err != nil {
		return nil, err
	}
	var kwJSON json.RawMessage
	if len(keywords) > 0 {
		kwJSON, err = json.Marshal(keywords)
		if err != nil {
			return nil, err
		}
	} else {
		kwJSON = json.RawMessage("[]")
	}
	return AddSegment(ctx, workspaceId, appId, libraryId, 0, st, content, nil, nil, kwJSON, false, SegmentMeta{
		MemoryType: mt,
		IsSummary:  false,
		MemoryDate: "",
		Importance: 0,
	})
}

func UpdateManualLibrarySegment(
	ctx context.Context,
	idx MemorySegmentIndexer,
	workspaceId, appId, libraryId, segmentId string,
	content *string,
	keywords *[]string,
) error {
	if idx == nil {
		return exceptions.ErrInvalidArgument
	}
	if content == nil && keywords == nil {
		return exceptions.ErrInvalidArgument
	}
	if content != nil && strings.TrimSpace(*content) == "" {
		return exceptions.ErrInvalidArgument
	}

	var seg core_memory_segment.CoreMemorySegment
	err := database.DB.WithContext(ctx).
		Preload("Library").
		Where("id = ? AND library_id = ? AND workspace_id = ? AND app_id = ?",
			segmentId, libraryId, workspaceId, appId).
		First(&seg).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return exceptions.ErrMemorySegmentNotFound
		}
		return err
	}
	if seg.Library == nil || seg.Library.ID == "" {
		var lib core_memory_library.CoreMemoryLibrary
		if err := database.DB.WithContext(ctx).Where("id = ?", libraryId).First(&lib).Error; err != nil {
			return err
		}
		seg.Library = &lib
	}
	lib := *seg.Library

	newContent := seg.Content
	if content != nil {
		newContent = strings.TrimSpace(*content)
	}

	contentChanged := content != nil && newContent != seg.Content

	if contentChanged {
		keywordListForIndex := []string{}
		if keywords != nil {
			keywordListForIndex = *keywords
		} else {
			keywordListForIndex, err = memoryKeywordsListFromJSON(seg.Keywords)
			if err != nil {
				return err
			}
		}
		nodeID := derefString(seg.IndexNodeId)
		if nodeID != "" {
			if err := idx.DeleteSegmentNodes(ctx, workspaceId, appId, lib, []string{nodeID}); err != nil {
				return err
			}
			res, err := idx.WriteSegmentContent(ctx, workspaceId, appId, lib, newContent, MemorySegmentWriteIndexOption{
				IndexNodeID:   nodeID,
				IndexNodeHash: derefString(seg.IndexNodeHash),
				Source:        lib.SourceId,
				StartIndex:    seg.Position,
				SegmentType:   seg.SegmentType,
				Keywords:      keywordListForIndex,
				IsAutoKeyword: false,
			})
			if err != nil {
				return err
			}
			seg.Content = newContent
			seg.WordCount = utf8.RuneCountInString(newContent)
			seg.Tokens = tokenizers.GetNumTokens(newContent)
			seg.IndexNodeId = strPtr(res.IndexNodeID)
			seg.IndexNodeHash = strPtr(res.IndexNodeHash)
			b, err := json.Marshal(res.Keywords)
			if err != nil {
				return err
			}
			seg.Keywords = b
		} else {
			seg.Content = newContent
			seg.WordCount = utf8.RuneCountInString(newContent)
			seg.Tokens = tokenizers.GetNumTokens(newContent)
		}
	}

	if keywords != nil {
		if len(*keywords) == 0 {
			seg.Keywords = json.RawMessage("[]")
		} else {
			b, err := json.Marshal(*keywords)
			if err != nil {
				return err
			}
			seg.Keywords = b
		}
	}

	return database.DB.WithContext(ctx).Save(&seg).Error
}

func DeleteManualLibrarySegment(ctx context.Context, idx MemorySegmentIndexer, workspaceId, appId, libraryId, segmentId string) error {
	if idx == nil {
		return exceptions.ErrInvalidArgument
	}
	var seg core_memory_segment.CoreMemorySegment
	err := database.DB.WithContext(ctx).
		Preload("Library").
		Where("id = ? AND library_id = ? AND workspace_id = ? AND app_id = ?",
			segmentId, libraryId, workspaceId, appId).
		First(&seg).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return exceptions.ErrMemorySegmentNotFound
		}
		return err
	}
	if seg.Library == nil || seg.Library.ID == "" {
		var lib core_memory_library.CoreMemoryLibrary
		if err := database.DB.WithContext(ctx).Where("id = ?", libraryId).First(&lib).Error; err != nil {
			return err
		}
		seg.Library = &lib
	}
	lib := *seg.Library
	nodeID := derefString(seg.IndexNodeId)
	if nodeID != "" {
		if err := idx.DeleteSegmentNodes(ctx, workspaceId, appId, lib, []string{nodeID}); err != nil {
			return err
		}
	}
	return database.DB.WithContext(ctx).Delete(&seg).Error
}
