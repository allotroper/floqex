package dataset

import (
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/knowledge"
	"github.com/allotroper/floqex/microservice/library/deepcore/retrieval"
	"github.com/allotroper/floqex/microservice/library/deepcore/store"
)

var DefaultRetrievalModel = knowledge.RetrievalMethod{
	SearchMethod: retrieval.SemanticSearch,
	TopK:         2,
}

func SearchSegments(ds store.Dataset, query string, retrievalModel knowledge.RetrievalMethod, segmentType string) (docs []document.Document, err error) {
	if retrievalModel.SearchMethod == "" {
		retrievalModel = DefaultRetrievalModel
	}

	rerankModel := retrievalModel.RerankModel
	if retrievalModel.RerankModelOverride != nil && *retrievalModel.RerankModelOverride != "" {
		rerankModel = retrievalModel.RerankModelOverride
	}

	var scoreThreshold *float64
	if retrievalModel.ScoreThresholdEnable {
		scoreThreshold = retrievalModel.ScoreThreshold
	}
	return Retrieve(
		retrievalModel.SearchMethod,
		ds,
		query,
		retrievalModel.TopK,
		scoreThreshold,
		rerankModel,
		retrievalModel.RerankEnable,
		retrievalModel.Weights,
		segmentType,
	)
}
