package dataset

import (
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/exceptions"
	"github.com/allotroper/floqex/microservice/library/deepcore/knowledge"
	"github.com/allotroper/floqex/microservice/library/deepcore/retrieval"
	"github.com/allotroper/floqex/microservice/library/deepcore/source"
	"github.com/allotroper/floqex/microservice/library/deepcore/store"
)

func Retrieve(searchMethod string, ds store.Dataset, query string, topK int,
	scoreThreshold *float64, rerankModel *string, rerankEnable bool, weights *knowledge.Weights, segmentType string) ([]document.Document, error) {
	if query == "" || ds.ID == "" {
		return []document.Document{}, exceptions.ErrInvalidArgument
	}

	switch searchMethod {
	case retrieval.SemanticSearch:
		return source.EmbeddingSearch(ds, query, topK, scoreThreshold, rerankModel, rerankEnable, segmentType)
	case retrieval.KeywordsSearch:
		return source.KeywordsSearch(ds, query, topK, scoreThreshold, rerankModel, rerankEnable, segmentType)
	case retrieval.HybridSearch:
		return source.HybridSearch(ds, query, topK, scoreThreshold, rerankModel, rerankEnable, weights, segmentType)
	default:
		return []document.Document{}, nil
	}
}
