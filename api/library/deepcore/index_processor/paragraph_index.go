package index_processor

import (
	"errors"
	"strings"

	"github.com/allotroper/floqex/api/library/deepcore/cleaner"
	"github.com/allotroper/floqex/api/library/deepcore/document"
	"github.com/allotroper/floqex/api/library/deepcore/extractor"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/model"
	"github.com/allotroper/floqex/api/library/hash"
	"github.com/google/uuid"
)

const IndexTypeParagraph = "text"

type ParagraphIndex struct {
}

func (pi *ParagraphIndex) Extract(container extractor.ExtractContainer, args ...interface{}) ([]document.Document, error) {
	if len(args) == 0 {
		return nil, errors.New("args is empty")
	}

	processingRule, ok := args[0].(knowledge.ProcessRule)
	if !ok {
		return nil, errors.New("args is not knowledge.ProcessRule")
	}

	extract, err := extractor.Extract(
		container,
		processingRule.Mode == knowledge.ModeAutomatic ||
			processingRule.Mode == knowledge.ModeHierarchical,
		nil,
	)

	if err != nil {
		return nil, err
	}

	return extract, nil
}

func (pi *ParagraphIndex) Transform(documents []document.Document, args ...interface{}) ([]document.Document, error) {
	if len(args) == 0 {
		return nil, errors.New("args is empty")
	}

	processingRule, ok := args[0].(knowledge.ProcessRule)
	if !ok {
		return nil, errors.New("args is not knowledge.ProcessRule")
	}

	var entity *model.Entity
	if len(args) > 1 {
		entity, _ = args[1].(*model.Entity)
	}
	return transform(documents, processingRule, entity, 0)
}

// Preview stops after limit usable chunks, including when removal of leading
// markup or whitespace leaves some raw chunks empty.
func Preview(doc document.Document, rule knowledge.ProcessRule, entity *model.Entity, limit int) ([]document.Document, error) {
	if limit <= 0 {
		return nil, errors.New("preview limit must be positive")
	}
	return transform([]document.Document{doc}, rule, entity, limit)
}

func transform(documents []document.Document, processingRule knowledge.ProcessRule, entity *model.Entity, limit int) ([]document.Document, error) {
	var rules knowledge.Rules
	if processingRule.Mode == knowledge.ModeAutomatic {
		rules = knowledge.AutomaticRules()
	} else {
		rules = processingRule.Rules
	}

	if rules.Segmentation.Separator == "" {
		return nil, errors.New("segmentation is nil")
	}

	splitter, err := getSplitter(
		processingRule.Mode,
		rules.Segmentation.Separator,
		rules.Segmentation.MaxTokens,
		rules.Segmentation.ChunkOverlap,
		entity,
	)

	if err != nil {
		return nil, err
	}

	allDocs := []document.Document{}
	for _, doc := range documents {
		text := cleaner.Clean(doc.PageContent, processingRule)
		if strings.TrimSpace(text) == "" {
			continue
		}
		for chunk := range splitter.SplitTextSeq(text) {
			if strings.TrimSpace(chunk) == "" {
				continue
			}
			content := cleaner.RemoveLeadingSymbols(chunk)
			if content == "" {
				continue
			}
			meta := doc.MetaData
			meta.DocumentId = uuid.New().String()
			meta.DocumentHash = hash.TextHash(chunk)
			allDocs = append(allDocs, document.Document{PageContent: content, MetaData: meta})
			if limit > 0 && len(allDocs) == limit {
				return allDocs, nil
			}
		}
	}
	return allDocs, nil
}
