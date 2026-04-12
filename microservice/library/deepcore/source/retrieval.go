package source

import (
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/knowledge"
	"github.com/allotroper/floqex/microservice/library/deepcore/rerank"
	"github.com/allotroper/floqex/microservice/library/deepcore/retrieval"
	"github.com/allotroper/floqex/microservice/library/deepcore/store"
	"github.com/allotroper/floqex/microservice/library/deepcore/vector"
	"github.com/allotroper/floqex/microservice/library/deepcore/vector/utils"
)

func EmbeddingSearch(ds store.Dataset, query string, topK int,
	scoreThreshold *float64, rerankModel *string, rerankEnable bool, segmentType string) ([]document.Document, error) {
	useRerank := shouldUseRerank(retrieval.SemanticSearch, rerankModel, rerankEnable)
	searchTopK := topK
	if useRerank && topK > 0 {
		searchTopK = topK * 10
	}

	v := vector.New(ds, nil)
	args := map[string]interface{}{
		"top_k":           searchTopK,
		"score_threshold": scoreThreshold,
	}
	if segmentType != "" {
		args["segment_type"] = segmentType
	}
	searchResult, err := v.SearchByQuery(query, args)
	if err != nil {
		return nil, err
	}

	if len(searchResult) != 0 {
		if useRerank {
			rc := rerank.NewClient(ds.ProviderHost, ds.ProviderSecret)
			reranked, rerankErr := rc.RerankDocuments(query, searchResult, *rerankModel, topK)
			if rerankErr != nil {
				return nil, rerankErr
			}
			searchResult = reranked
		}
	}

	return searchResult, nil
}

func KeywordsSearch(ds store.Dataset, query string, topK int, scoreThreshold *float64, rerankModel *string, rerankEnable bool, segmentType string) ([]document.Document, error) {
	searchTopK := topK
	if rerankEnable && rerankModel != nil && *rerankModel != "" && topK > 0 {
		searchTopK = topK * 10
	}

	v := vector.New(ds, nil)
	args := map[string]interface{}{
		"top_k":           searchTopK,
		"score_threshold": scoreThreshold,
	}
	if segmentType != "" {
		args["segment_type"] = segmentType
	}
	results, err := v.SearchByBM25Query(query, args)
	if err != nil {
		return nil, err
	}

	if len(results) != 0 && rerankEnable && rerankModel != nil && *rerankModel != "" {
		rc := rerank.NewClient(ds.ProviderHost, ds.ProviderSecret)
		reranked, rerankErr := rc.RerankDocuments(query, results, *rerankModel, topK)
		if rerankErr != nil {
			return nil, rerankErr
		}
		results = reranked
	}
	return results, nil
}

func HybridSearch(ds store.Dataset, query string, topK int, scoreThreshold *float64, rerankModel *string, rerankEnable bool, weights *knowledge.Weights, segmentType string) ([]document.Document, error) {
	v := vector.New(ds, nil)
	alpha := hybridAlphaFromWeights(weights)
	useRerank := shouldUseRerank(retrieval.HybridSearch, rerankModel, rerankEnable)

	searchTopK := topK
	if useRerank && topK > 0 {
		searchTopK = topK * 10
	}

	args := map[string]interface{}{
		"top_k":           searchTopK,
		"score_threshold": scoreThreshold,
		"alpha":           alpha,
	}
	if segmentType != "" {
		args["segment_type"] = segmentType
	}
	if useRerank {
		args["hybrid_linear_fusion"] = false
	} else {
		args["hybrid_linear_fusion"] = true
	}

	results, err := v.SearchHybridByQuery(query, args)
	if err != nil {
		return nil, err
	}

	if len(results) != 0 && useRerank && !utils.HybridLinearFusionFromArgs(args) {
		rc := rerank.NewClient(ds.ProviderHost, ds.ProviderSecret)
		reranked, rerankErr := rc.RerankDocuments(query, results, *rerankModel, topK)
		if rerankErr != nil {
			return nil, rerankErr
		}
		results = reranked
	}
	return results, nil
}

func hybridAlphaFromWeights(weights *knowledge.Weights) float32 {
	if weights == nil || weights.Vector == nil || weights.Keyword == nil {
		return 0.5
	}
	vw := weights.Vector.Weight
	kw := weights.Keyword.Weight
	if vw+kw < 1e-9 {
		return 0.5
	}
	return float32(vw / (vw + kw))
}

func shouldUseRerank(searchMethod string, rerankModel *string, rerankEnable bool) bool {
	if !rerankEnable {
		return false
	}
	return rerankModel != nil &&
		*rerankModel != "" &&
		(searchMethod == retrieval.SemanticSearch || searchMethod == retrieval.HybridSearch)
}
