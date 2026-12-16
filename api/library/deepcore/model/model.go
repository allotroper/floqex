package model

import (
	"errors"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
)

type Entity struct {
	Provider  model_provider.Provider
	Model     string
	ModelType string
}

func NewEntity(provider string, model string, modelType string) (*Entity, error) {
	if provider == "" {
		return nil, errors.New("provider is empty")
	}

	if model == "" {
		return nil, errors.New("model is empty")
	}

	if modelType == "" {
		return nil, errors.New("modelType is empty")
	}

	if !model_provider.SupportsModelType(provider, modelType) {
		return nil, errors.New("unsupported model type for provider")
	}
	p, err := model_provider.Register(provider, nil)
	if err != nil {
		return nil, err
	}

	return &Entity{
		Provider:  p,
		Model:     model,
		ModelType: modelType,
	}, nil
}

func NewDefaultEntity(modelType string) *Entity {
	var entity *Entity
	switch modelType {
	case constant.LLM:
		entity, _ = NewEntity(constant.OPENAI, LlmQwen314b, constant.LLM)
	case constant.TextEmbedding:
		entity, _ = NewEntity(constant.OPENAI, TextEmbeddingM3ELarge, constant.TextEmbedding)
	}

	return entity
}

func BelongToType(m string) string {
	modelTypeMaps := map[string][]string{
		constant.LLM: {
			LlmQwen257bInstruct,
			LlmQwen2514bInstruct,
			LlmQwen38b,
			LlmQwen314b,
		},

		constant.TextEmbedding: {
			TextEmbeddingM3ELarge,
		},
	}

	for k, v := range modelTypeMaps {
		for _, vv := range v {
			if vv == m {
				return k
			}
		}
	}
	return ""
}

func BelongToProvider(m string) string {
	providerMaps := map[string][]string{
		constant.OPENAI: {
			// LLM
			LlmQwen257bInstruct,
			LlmQwen2514bInstruct,
			LlmQwen38b,
			LlmQwen314b,

			// Text Embedding
			TextEmbeddingM3ELarge,
		},
	}

	for k, v := range providerMaps {
		for _, vv := range v {
			if vv == m {
				return k
			}
		}
	}
	return ""
}
