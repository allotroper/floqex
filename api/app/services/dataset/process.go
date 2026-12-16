package dataset

import (
	"errors"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/library/convertor"
	"github.com/allotroper/floqex/api/library/deepcore/document"
	"github.com/allotroper/floqex/api/library/deepcore/extractor"
	"github.com/allotroper/floqex/api/library/deepcore/index_processor"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/model"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/logger"
)

func IndexingPreview(workspaceId string, datasetId *string, extract extractor.ExtractContainer, processRule knowledge.ProcessRule, IndexingMethod string) (previewTexts []document.Document, totalSegments int, err error) {
	var entity *model.Entity
	if datasetId != nil {
		dataset := core_dataset.Get(*datasetId)
		if dataset.ID == "" || dataset.WorkspaceId != workspaceId {
			return nil, 0, exceptions.ErrCoreDatasetNotFound
		}
		if dataset.IndexingMethod == store.IndexingMethodExpensive || IndexingMethod == store.IndexingMethodExpensive {
			if dataset.Provider != "" && dataset.Model != nil {
				entity, err = model.NewEntity(dataset.Provider, *dataset.Model, model.BelongToType(*dataset.Model))
				if err != nil {
					return nil, 0, err
				}
			} else {
				entity = model.NewDefaultEntity(constant.TextEmbedding)
			}
		}
	} else {
		if IndexingMethod == store.IndexingMethodExpensive {
			entity = model.NewDefaultEntity(constant.TextEmbedding)
		}
	}

	if err := normalizeProcessRule(&processRule); err != nil {
		return nil, 0, err
	}
	indexProcessor := index_processor.Init(index_processor.IndexTypeParagraph)
	textDocs, err := indexProcessor.Extract(extract, processRule)
	if err != nil {
		logger.ErrorString("IndexingPreview", "Extract", "Document extraction failed")
		return nil, 0, errors.New("无法读取文档，请确认文件完整后重新上传")
	}
	documents, err := indexProcessor.Transform(
		textDocs,
		processRule,
		entity,
	)
	if err != nil {
		logger.ErrorString("IndexingPreview", "Transform", err.Error())
		return nil, 0, err
	}
	if len(documents) == 0 {
		return nil, 0, convertor.ErrNoText
	}
	previewTexts = []document.Document{}
	totalSegments = len(documents)
	for _, doc := range documents {
		if len(previewTexts) >= 10 {
			break
		}
		previewTexts = append(previewTexts, doc)
	}

	return previewTexts, totalSegments, nil
}
