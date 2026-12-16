package index_processor

import (
	"errors"
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/extractor"
	"github.com/allotroper/floqex/microservice/library/deepcore/knowledge"
	"github.com/allotroper/floqex/microservice/library/deepcore/model"
	"github.com/allotroper/floqex/microservice/library/deepcore/splitter"
	"github.com/allotroper/floqex/microservice/library/deepcore/store"
	"github.com/spf13/cast"
	"strings"
)

type IndexProcessor interface {
	Extract(container extractor.ExtractContainer, args ...interface{}) ([]document.Document, error)
	Transform(documents []document.Document, args ...interface{}) ([]document.Document, error)
	Load(dataset store.Dataset, documents []document.Document, args map[string]interface{}) error
	Clean(dataset store.Dataset, nodeIds []string, args map[string]interface{}) error
}

func Init(indexType string) IndexProcessor {
	switch indexType {
	case IndexTypeParagraph:
		return &ParagraphIndex{}
	}

	return nil
}

func getSplitter(processRuleMode string, separator string, maxTokens int, chunkOverlap int, embeddingModelEntity *model.Entity) (splitter.TextSplitter, error) {
	var characterSplitter splitter.TextSplitter
	if processRuleMode == knowledge.ModeManual || processRuleMode == knowledge.ModeHierarchical {
		maxSegmentationTokensLength := 4000
		if maxTokens < 50 || maxTokens > maxSegmentationTokensLength {
			return nil, errors.New("max_tokens is out of range, between 50 and " + cast.ToString(maxSegmentationTokensLength))
		}

		if chunkOverlap < 0 || chunkOverlap >= maxTokens {
			return nil, errors.New("分段重叠长度必须大于等于 0 且小于最大长度")
		}
		if separator != "" {
			separator = strings.Replace(separator, "\\n", "\n", -1)
		}

		characterSplitter = splitter.FromEncoder(
			splitter.FixedRecursiveCharacterTextSplitter{
				EnhanceRecursiveCharacterTextSplitter: splitter.EnhanceRecursiveCharacterTextSplitter{
					BaseTextSplitter: splitter.BaseTextSplitter{
						ChunkSize:    maxTokens,
						ChunkOverlap: chunkOverlap,
					},
					Separators: []string{"\n\n", "\n", "。", ". ", " ", ""},
				},
				FixedSeparator: separator,
			},
			embeddingModelEntity,
		)

	} else {
		characterSplitter = splitter.FromEncoder(
			splitter.EnhanceRecursiveCharacterTextSplitter{
				BaseTextSplitter: splitter.BaseTextSplitter{
					ChunkSize:    500,
					ChunkOverlap: 50,
				},
				Separators: []string{"\n\n", "\n", "。", ". ", " ", ""},
			},
			embeddingModelEntity,
		)
	}

	return characterSplitter, nil
}
