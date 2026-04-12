package vector

import (
	"errors"
	"strings"

	"google.golang.org/grpc"

	"github.com/allotroper/floqex/microservice/config"
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/embedder"
	"github.com/allotroper/floqex/microservice/library/deepcore/model"
	"github.com/allotroper/floqex/microservice/library/deepcore/store"
	"github.com/allotroper/floqex/microservice/library/deepcore/vector/utils"
	"github.com/allotroper/floqex/microservice/library/deepcore/vector/vdb"
)

type Vector struct {
	Dataset   store.Dataset
	processor vdb.BaseVector
	embedder  embedder.BaseEmbedder
}

func New(dataset store.Dataset, embedderCallbackConn *grpc.ClientConn) *Vector {
	v := &Vector{
		Dataset: dataset,
	}
	v.processor = v.initVector()
	v.embedder = v.getEmbedder(embedderCallbackConn)

	return v
}

func (v *Vector) initVector() vdb.BaseVector {
	switch config.LoadVector().Driver {
	case "weaviate":
		return vdb.NewWeaviate(v.Dataset)
	default:
		return nil
	}
}

func (v *Vector) getEmbedder(embedderCallbackConn *grpc.ClientConn) embedder.BaseEmbedder {
	var entity *model.Entity
	if v.Dataset.IndexingMethod == store.IndexingMethodExpensive {
		if v.Dataset.Provider != "" {
			entity = model.NewEntity(
				v.Dataset.Provider,
				v.Dataset.Model,
				model.TextEmbedding,
				model.RuntimeConfig{
					Host:      v.Dataset.ProviderHost,
					SecretKey: v.Dataset.ProviderSecret,
				},
			)
		} else {
			entity = model.NewDefaultEntity(model.TextEmbedding)
		}
	}
	return embedder.New(entity, embedderCallbackConn)
}

func (v *Vector) Create(docs []document.Document) error {
	if len(docs) > 0 {
		var texts []string
		for _, doc := range docs {
			texts = append(texts, doc.PageContent)
		}
		embeddings, err := v.embedder.EmbedTexts(texts)
		if err != nil {
			return err
		}
		if err = v.processor.Create(docs, embeddings); err != nil {
			return err
		}
	}
	return nil
}

func (v *Vector) DeleteNodeByIds(ids []string) error {
	return v.processor.DeleteNodeByIds(ids)
}

func (v *Vector) Delete() error {
	if v.processor == nil {
		return errors.New("vector processor not initialized")
	}
	if v.Dataset.Collection.Name == "" && strings.TrimSpace(v.Dataset.ID) == "" {
		return errors.New("collection name and dataset id are empty")
	}
	return v.processor.Delete()
}

func (v *Vector) SearchByQuery(query string, args map[string]interface{}) ([]document.Document, error) {
	if v.processor == nil {
		return nil, errors.New("vector processor not initialized")
	}
	embed, _, err := v.embedder.EmbedText(query)
	if err != nil {
		return nil, err
	}
	return v.processor.SearchByVector(embed, args)
}

func (v *Vector) SearchByBM25Query(query string, args map[string]interface{}) ([]document.Document, error) {
	if v.processor == nil {
		return nil, errors.New("vector processor not initialized")
	}
	return v.processor.SearchByBM25(query, args)
}

func buildHybridCandidateArgs(args map[string]interface{}, topK int) map[string]interface{} {
	out := map[string]interface{}{
		"top_k": topK,
	}
	if args == nil {
		return out
	}
	if segmentType, ok := args["segment_type"]; ok {
		out["segment_type"] = segmentType
	}
	return out
}

func (v *Vector) SearchHybridByQuery(query string, args map[string]interface{}) ([]document.Document, error) {
	if v.processor == nil {
		return nil, errors.New("vector processor not initialized")
	}
	if v.embedder == nil {
		return nil, errors.New("embedding not configured for hybrid search")
	}
	embed, _, err := v.embedder.EmbedText(query)
	if err != nil {
		return nil, err
	}
	topK := utils.TopKFromArgs(args, 4)
	minScore := utils.MinScoreFromArgs(args)
	candidateTopK := utils.CandidateTopKFromArgs(args, topK)

	candidateArgs := buildHybridCandidateArgs(args, candidateTopK)
	vectorDocs, err := v.processor.SearchByVector(embed, candidateArgs)
	if err != nil {
		return nil, err
	}
	bm25Docs, err := v.processor.SearchByBM25(query, candidateArgs)
	if err != nil {
		return nil, err
	}

	var fusedDocs []document.Document
	if utils.HybridLinearFusionFromArgs(args) {
		alpha := utils.AlphaFromArgs(args)
		fusedDocs = utils.FuseByWeightedLinear(vectorDocs, bm25Docs, alpha, minScore)
	} else {
		fusedDocs = utils.FuseByRRF(vectorDocs, bm25Docs, utils.RRFKFromArgs(args), minScore)
	}
	if topK > 0 && len(fusedDocs) > topK {
		fusedDocs = fusedDocs[:topK]
	}
	return fusedDocs, nil
}
