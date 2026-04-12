package embedder

import (
	"errors"
	"github.com/allotroper/floqex/microservice/library/deepcore/model"
	"github.com/allotroper/floqex/microservice/library/logger"
)

type DefaultEmbedder struct {
	model *model.Entity
}

func (e *DefaultEmbedder) EmbedText(text string) (embed []float32, options map[string]interface{}, err error) {
	if e.model.Provider == nil || e.model.Model == "" || e.model.ModelType != model.TextEmbedding {
		return nil, nil, errors.New("not text-embedding model")
	}

	embed, err = e.model.Provider.TextEmbedding(text)
	if err != nil {
		logger.ErrorString("CacheEmbedder", "EmbedText", err.Error())
		return nil, nil, err
	}

	return
}

func (e *DefaultEmbedder) EmbedTexts(texts []string) ([][]float32, error) {
	if e.model.Provider == nil || e.model.Model == "" || e.model.ModelType != model.TextEmbedding {
		return nil, errors.New("not text-embedding model")
	}

	var embeds [][]float32
	for _, text := range texts {
		embed, _, err := e.EmbedText(text)
		if err != nil {
			return nil, err
		}
		embeds = append(embeds, embed)
	}

	return embeds, nil
}
