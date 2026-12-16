package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/allotroper/floqex/api/app/models/core_memory_segment"
	datasetSvc "github.com/allotroper/floqex/api/app/services/dataset"
	"github.com/allotroper/floqex/api/library/database"
	deepmemory "github.com/allotroper/floqex/api/library/deepcore/memory"
	modelbase "github.com/allotroper/floqex/api/library/deepcore/model_provider/base"

	"gorm.io/gorm"
)

type SegmentMeta struct {
	MemoryType string
	IsSummary  bool
	MemoryDate string
	Importance int
}

type ShortTermWriteOption struct {
	Scope                  string
	CompressRoundThreshold int
	CompressTokenThreshold int
	CompressHourThreshold  int
	SummaryModel           SummaryModelConfig
}

type ShortTermWriteResult struct {
	LibraryID        string
	InsertedSegment  string
	SummarySegmentID string
	Compressed       bool
}

type SummaryModelConfig struct {
	ProviderID string
	ModelID    string
	Params     modelbase.ChatParams
}

func WriteShortTermMemory(
	ctx context.Context,
	workspaceId, appId, conversationID, content string,
	opt ShortTermWriteOption,
) (ShortTermWriteResult, error) {
	if strings.TrimSpace(conversationID) == "" {
		return ShortTermWriteResult{}, fmt.Errorf("conversation_id(source_id) is required for short-term memory")
	}
	if strings.TrimSpace(content) == "" {
		return ShortTermWriteResult{}, fmt.Errorf("content is required")
	}
	if opt.CompressRoundThreshold <= 0 {
		opt.CompressRoundThreshold = 20
	}
	if opt.CompressTokenThreshold <= 0 {
		opt.CompressTokenThreshold = 3000
	}
	if opt.CompressHourThreshold <= 0 {
		opt.CompressHourThreshold = 24
	}

	now := time.Now()
	date := now.Format("2006-01-02")
	leanInput := simplifyRoundContent(content)
	lean, err := simplifyRoundContentByModel(ctx, workspaceId, opt.SummaryModel, now, leanInput)
	if err != nil {
		return ShortTermWriteResult{}, err
	}

	lib, seg, err := AddSegmentWithLibrary(
		ctx,
		workspaceId, appId, "",
		opt.Scope,
		deepmemory.SourceTypeConversation, conversationID,
		0,
		deepmemory.SegmentTypeShortLean,
		lean,
		nil, nil, json.RawMessage("[]"),
		true,
		SegmentMeta{
			MemoryType: deepmemory.MemoryTypeShortTerm,
			IsSummary:  false,
			MemoryDate: date,
			Importance: 1,
		},
	)
	if err != nil {
		return ShortTermWriteResult{}, err
	}

	var unsummarized []core_memory_segment.CoreMemorySegment
	if err := database.DB.WithContext(ctx).
		Where("library_id = ? AND memory_type = ? AND is_summary = ? AND enable = ?", lib.ID, deepmemory.MemoryTypeShortTerm, false, true).
		Order("position ASC").
		Find(&unsummarized).Error; err != nil {
		return ShortTermWriteResult{}, err
	}

	result := ShortTermWriteResult{
		LibraryID:       lib.ID,
		InsertedSegment: seg.ID,
	}
	if opt.CompressRoundThreshold <= 0 {
		return result, nil
	}
	ds := memoryDatasetFromLibrary(*lib)
	for len(unsummarized) >= opt.CompressRoundThreshold {
		candidates := unsummarized[:opt.CompressRoundThreshold]

		summaryContent, err := summarizeByModel(ctx, workspaceId, conversationID, opt.SummaryModel, candidates)
		if err != nil {
			return result, err
		}

		ids := make([]string, 0, len(candidates))
		for _, c := range candidates {
			ids = append(ids, c.ID)
		}
		_, summarySeg, err := AddSegmentWithLibrary(
			ctx,
			workspaceId, appId, "",
			opt.Scope,
			deepmemory.SourceTypeConversation, conversationID,
			0,
			deepmemory.SegmentTypeShortStructured,
			summaryContent,
			nil, nil, json.RawMessage("[]"),
			true,
			SegmentMeta{
				MemoryType: deepmemory.MemoryTypeShortTerm,
				IsSummary:  true,
				MemoryDate: date,
				Importance: 2,
			},
		)
		if err != nil {
			return result, err
		}

		nodeIDs := uniqueNodeIDsFromSegments(candidates)
		if err := database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if len(nodeIDs) > 0 {
				if err := datasetSvc.DeleteSegmentNodes(ctx, ds, nodeIDs); err != nil {
					return fmt.Errorf("delete old short-term nodes from vector store failed: %w", err)
				}
			}
			if err := tx.Where("id IN ?", ids).Delete(&core_memory_segment.CoreMemorySegment{}).Error; err != nil {
				return err
			}
			return nil
		}); err != nil {
			_ = cleanupSummarySegment(ctx, summarySeg.ID, summarySeg.IndexNodeId, ds)
			return result, err
		}

		result.Compressed = true
		result.SummarySegmentID = summarySeg.ID
		unsummarized = unsummarized[opt.CompressRoundThreshold:]
	}
	return result, nil
}
