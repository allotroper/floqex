package source

import (
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/knowledge"
	"github.com/allotroper/floqex/microservice/library/deepcore/rerank"
	"github.com/allotroper/floqex/microservice/library/deepcore/store"
	"github.com/allotroper/floqex/microservice/library/deepcore/vector"
)

func EmbeddingSearch(ds store.Dataset, query string, topK int,
	scoreThreshold *float64, rerankModel *string, rerankEnable bool, segmentType string) ([]document.Document, error) {
	useRerank := shouldUseRerank(rerankModel, rerankEnable)
	v := vector.New(ds, nil)
	results, err := v.SearchByQuery(query, retrievalArgs(topK, scoreThreshold, useRerank, segmentType))
	if err != nil || !useRerank {
		return results, err
	}
	return rerankResults(ds, query, results, *rerankModel, topK, scoreThreshold)
}

func KeywordsSearch(ds store.Dataset, query string, topK int, scoreThreshold *float64, rerankModel *string, rerankEnable bool, segmentType string) ([]document.Document, error) {
	useRerank := shouldUseRerank(rerankModel, rerankEnable)
	v := vector.New(ds, nil)
	results, err := v.SearchByBM25Query(query, retrievalArgs(topK, scoreThreshold, useRerank, segmentType))
	if err != nil || !useRerank {
		return results, err
	}
	return rerankResults(ds, query, results, *rerankModel, topK, scoreThreshold)
}

func HybridSearch(ds store.Dataset, query string, topK int, scoreThreshold *float64, rerankModel *string, rerankEnable bool, weights *knowledge.Weights, segmentType string) ([]document.Document, error) {
	useRerank := shouldUseRerank(rerankModel, rerankEnable)
	args := retrievalArgs(topK, scoreThreshold, useRerank, segmentType)
	args["alpha"] = hybridAlphaFromWeights(weights)
	args["hybrid_linear_fusion"] = !useRerank
	v := vector.New(ds, nil)
	results, err := v.SearchHybridByQuery(query, args)
	if err != nil || !useRerank {
		return results, err
	}
	return rerankResults(ds, query, results, *rerankModel, topK, scoreThreshold)
}

func retrievalArgs(topK int, scoreThreshold *float64, useRerank bool, segmentType string) map[string]interface{} {
	searchTopK := topK
	if useRerank && topK > 0 {
		searchTopK = topK * 10
	}
	args := map[string]interface{}{"top_k": searchTopK}
	// 启用模型重排时，阈值只适用于模型的相关度分数。
	if !useRerank && scoreThreshold != nil {
		args["score_threshold"] = scoreThreshold
	}
	if segmentType != "" {
		args["segment_type"] = segmentType
	}
	return args
}

func rerankResults(ds store.Dataset, query string, docs []document.Document, model string, topK int, scoreThreshold *float64) ([]document.Document, error) {
	if len(docs) == 0 {
		return docs, nil
	}
	host, secret := ds.ProviderHost, ds.ProviderSecret
	if ds.RerankProvider != "" {
		host, secret = ds.RerankProviderHost, ds.RerankProviderSecret
	}
	client := rerank.NewClient(host, secret)
	if ds.RerankProvider == "dashscope" {
		var err error
		client, err = rerank.NewDashScopeClient(host, secret)
		if err != nil {
			return nil, err
		}
	}
	ranked, err := client.RerankDocuments(query, docs, model, topK)
	if err != nil || scoreThreshold == nil {
		return ranked, err
	}
	minimum := float32(*scoreThreshold)
	filtered := ranked[:0]
	for _, doc := range ranked {
		if doc.MetaData.Score != nil && *doc.MetaData.Score >= minimum {
			filtered = append(filtered, doc)
		}
	}
	return filtered, nil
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

func shouldUseRerank(rerankModel *string, rerankEnable bool) bool {
	return rerankEnable && rerankModel != nil && *rerankModel != ""
}
