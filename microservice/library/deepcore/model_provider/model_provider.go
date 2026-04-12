package model_provider

import (
	"fmt"
	"strings"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/openai"
)

const OPENAI = "openai"

type ModelProviderInterface interface {
	TextEmbedding(text string) ([]float32, error)
}

type RuntimeConfig struct {
	Host      string
	SecretKey string
}

func Make(name string, model string, runtime ...RuntimeConfig) ModelProviderInterface {
	var cfg RuntimeConfig
	if len(runtime) > 0 {
		cfg = runtime[0]
	}

	switch name {
	case OPENAI:
		return &openai.Provider{
			Model:     model,
			Host:      cfg.Host,
			SecretKey: cfg.SecretKey,
		}
	default:
		return nil
	}
}

func MakeChatProvider(name string) (base.ChatProviderInterface, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case OPENAI:
		return &openai.Provider{}, nil
	default:
		return nil, fmt.Errorf("unsupported provider: %s", name)
	}
}

func ProviderToName(provider ModelProviderInterface) string {
	switch provider.(type) {
	case *openai.Provider:
		return OPENAI
	default:
		return ""
	}
}
