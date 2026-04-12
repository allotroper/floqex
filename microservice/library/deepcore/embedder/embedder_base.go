package embedder

import (
	"google.golang.org/grpc"
	"github.com/allotroper/floqex/microservice/library/deepcore/model"
)

type BaseEmbedder interface {
	EmbedText(text string) (embed []float32, options map[string]interface{}, err error)
	EmbedTexts(texts []string) ([][]float32, error)
}

func New(model *model.Entity, embedderCallbackConn *grpc.ClientConn) BaseEmbedder {
	if embedderCallbackConn != nil {
		return &CacheEmbedder{model: model, client: embedderCallbackConn}
	}

	return &DefaultEmbedder{model: model}
}
