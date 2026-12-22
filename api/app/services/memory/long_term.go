package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/models/core_memory_library"
	"github.com/allotroper/floqex/api/app/models/core_memory_segment"
	datasetSvc "github.com/allotroper/floqex/api/app/services/dataset"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/document"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	deepmemory "github.com/allotroper/floqex/api/library/deepcore/memory"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/base/tokenizers"

	"gorm.io/gorm"
)

const (
	semanticSearchMethod            = "semantic_search"
	defaultLongTermDedupTopK        = 8
	defaultLongTermDedupUpdateScore = float32(0.85)
	defaultLongTermDedupSkipScore   = float32(0.95)
)

type LongTermWriteOption struct {
	Scope         string
	SummaryModel  SummaryModelConfig
	DedupTopK     int
	DedupMinScore float32
}

type LongTermWriteResult struct {
	Wrote         bool
	SkippedReason string
	SegmentID     string
	LibraryID     string
}

func WriteLongTermMemory(
	ctx context.Context,
	workspaceID, appID, userID, content string,
	opt LongTermWriteOption,
) (LongTermWriteResult, error) {
	scope := opt.Scope
	if scope == "" {
		scope = deepmemory.ScopeMemory
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return LongTermWriteResult{}, fmt.Errorf("content is required")
	}

	keep, err := judgeLongTermWorthiness(ctx, workspaceID, opt.SummaryModel, content)
	if err != nil {
		return LongTermWriteResult{}, err
	}
	if !keep {
		return LongTermWriteResult{SkippedReason: "not_worthy"}, nil
	}

	facts, err := extractLongTermFacts(ctx, workspaceID, opt.SummaryModel, content)
	if err != nil {
		return LongTermWriteResult{}, err
	}
	if strings.TrimSpace(facts) == "" {
		return LongTermWriteResult{SkippedReason: "empty_facts"}, nil
	}

	updateScore := resolveLongTermDedupUpdateScore(opt.DedupMinScore)
	rm := buildLongTermDedupRetrievalMethod(opt.DedupTopK, updateScore)

	docs, err := SearchContent(
		ctx,
		workspaceID,
		appID,
		scope,
		deepmemory.SourceTypeUser,
		userID,
		facts,
		rm,
		deepmemory.SegmentTypeLongFact,
	)
	if err != nil {
		return LongTermWriteResult{}, err
	}

	bestDoc, bestScore, matched := pickBestLongTermMatch(docs)
	if matched && bestScore >= defaultLongTermDedupSkipScore {
		return LongTermWriteResult{SkippedReason: "duplicate"}, nil
	}
	if matched && bestScore >= updateScore && strings.TrimSpace(bestDoc.MetaData.DocumentId) != "" {
		seg, err := getLongTermSegmentByNodeID(ctx, workspaceID, appID, scope, userID, bestDoc.MetaData.DocumentId)
		if err != nil {
			return LongTermWriteResult{}, err
		}
		if err := updateLongTermSegment(ctx, workspaceID, appID, facts, seg); err != nil {
			return LongTermWriteResult{}, err
		}
		return LongTermWriteResult{
			Wrote:     true,
			SegmentID: seg.ID,
			LibraryID: seg.LibraryId,
		}, nil
	}

	lib, seg, err := AddSegmentWithLibrary(
		ctx,
		workspaceID, appID, userID,
		scope, deepmemory.SourceTypeUser, userID,
		0,
		deepmemory.SegmentTypeLongFact, facts, nil, nil, json.RawMessage("[]"),
		true,
		SegmentMeta{
			MemoryType: deepmemory.MemoryTypeLongTerm,
			IsSummary:  true,
			Importance: 3,
		},
	)
	if err != nil {
		return LongTermWriteResult{}, err
	}
	return LongTermWriteResult{
		Wrote:     true,
		SegmentID: seg.ID,
		LibraryID: lib.ID,
	}, nil
}

func buildLongTermDedupRetrievalMethod(topK int, minScore float32) knowledge.RetrievalMethod {
	out := knowledge.RetrievalMethod{
		SearchMethod: semanticSearchMethod,
	}
	if topK <= 0 {
		topK = defaultLongTermDedupTopK
	}
	out.TopK = topK
	th := float64(minScore)
	out.ScoreThresholdEnable = true
	out.ScoreThreshold = &th
	return out
}

func resolveLongTermDedupUpdateScore(minScore float32) float32 {
	if minScore <= 0 {
		return defaultLongTermDedupUpdateScore
	}
	return minScore
}

func pickBestLongTermMatch(docs []document.Document) (document.Document, float32, bool) {
	var (
		best      document.Document
		bestScore float32
		found     bool
	)
	for _, doc := range docs {
		score := doc.MetaData.Score
		if score <= 0 {
			continue
		}
		if !found || score > bestScore {
			best = doc
			bestScore = score
			found = true
		}
	}
	return best, bestScore, found
}

func getLongTermSegmentByNodeID(ctx context.Context, workspaceID, appID, scope, userID, nodeID string) (*core_memory_segment.CoreMemorySegment, error) {
	var seg core_memory_segment.CoreMemorySegment
	err := database.DB.WithContext(ctx).
		Model(&core_memory_segment.CoreMemorySegment{}).
		Preload("Library").
		Joins("INNER JOIN core_memory_libraries AS l ON l.id = core_memory_segments.library_id").
		Where(
			"core_memory_segments.workspace_id = ? AND core_memory_segments.app_id = ? AND core_memory_segments.memory_type = ? AND core_memory_segments.segment_type = ? AND core_memory_segments.enable = ? AND core_memory_segments.index_node_id = ?",
			workspaceID, appID, deepmemory.MemoryTypeLongTerm, deepmemory.SegmentTypeLongFact, true, nodeID,
		).
		Where(
			"l.workspace_id = ? AND l.app_id = ? AND l.scope = ? AND l.source_type = ? AND l.source_id = ? AND l.enable = ?",
			workspaceID, appID, scope, deepmemory.SourceTypeUser, userID, true,
		).
		First(&seg).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, fmt.Errorf("long-term memory segment not found for node_id=%s", nodeID)
		}
		return nil, err
	}
	return &seg, nil
}

func updateLongTermSegment(ctx context.Context, workspaceID, appID, facts string, seg *core_memory_segment.CoreMemorySegment) error {
	if seg == nil {
		return fmt.Errorf("segment is required")
	}

	nodeID := derefString(seg.IndexNodeId)
	if nodeID == "" {
		return fmt.Errorf("segment index_node_id is empty")
	}

	if seg.Library == nil || seg.Library.ID == "" {
		var lib core_memory_library.CoreMemoryLibrary
		if err := database.DB.WithContext(ctx).Where("id = ?", seg.LibraryId).First(&lib).Error; err != nil {
			return fmt.Errorf("memory library not found for segment %s: %w", seg.ID, err)
		}
		seg.Library = &lib
	}
	ds := memoryDatasetFromLibrary(*seg.Library)

	if err := datasetSvc.DeleteSegmentNodes(ctx, ds, []string{nodeID}); err != nil {
		return err
	}

	payload, err := datasetSvc.WriteSegment(ctx, workspaceID, appID, ds, facts, datasetSvc.WriteSegmentOption{
		IndexNodeID:   nodeID,
		Source:        seg.Library.SourceId,
		StartIndex:    seg.Position,
		SegmentType:   seg.SegmentType,
		IsAutoKeyword: true,
	})
	if err != nil {
		return err
	}

	seg.Content = facts
	seg.WordCount = utf8.RuneCountInString(facts)
	seg.Tokens = tokenizers.GetNumTokens(facts)
	seg.IndexNodeId = strPtr(payload.IndexNodeID)
	seg.IndexNodeHash = strPtr(payload.IndexNodeHash)
	b, err := json.Marshal(payload.Keywords)
	if err != nil {
		return err
	}
	seg.Keywords = b

	return database.DB.WithContext(ctx).Save(seg).Error
}
