package model

import (
	"errors"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider"
)

const LLM = "llm"
const TextEmbedding = "text-embedding"

type Entity struct {
	Provider  model_provider.ModelProviderInterface
	Model     string
	ModelType string
}

type RuntimeConfig struct {
	Host      string
	SecretKey string
}

func NewEntity(provider string, model string, modelType string, runtime ...RuntimeConfig) *Entity {
	var providerRuntime []model_provider.RuntimeConfig
	if len(runtime) > 0 {
		providerRuntime = append(providerRuntime, model_provider.RuntimeConfig{
			Host:      runtime[0].Host,
			SecretKey: runtime[0].SecretKey,
		})
	}

	return &Entity{
		Provider:  model_provider.Make(provider, model, providerRuntime...),
		Model:     model,
		ModelType: modelType,
	}
}

func NewDefaultEntity(modelType string) *Entity {
	switch modelType {
	case LLM:
		return NewEntity(model_provider.OPENAI, LlmQwen257bInstruct, LLM)
	case TextEmbedding:
		return NewEntity(model_provider.OPENAI, TextEmbeddingM3ELarge, TextEmbedding)
	}

	return nil
}

func BelongToType(m string) string {
	modelTypeMaps := map[string][]string{
		LLM: {
			LlmQwen257bInstruct,
		},

		TextEmbedding: {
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
		model_provider.OPENAI: {
			// LLM
			LlmQwen257bInstruct,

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

func (e *Entity) TextEmbedding(text string) ([]float32, error) {
	if e.Provider == nil || e.Model == "" || e.ModelType != TextEmbedding {
		return nil, errors.New("not text-embedding model")
	}
	return e.Provider.TextEmbedding(text)
}
