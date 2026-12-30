package model_provider

import (
	"context"
	"errors"
	"math"

	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/chat"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/dashscope"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/openai"
)

const (
	OPENAI    = "openai"
	DASHSCOPE = "dashscope"
)

type ModelProviderInterface interface {
	TextEmbedding(text string) ([]float32, error)
}

type dashScopeEmbedding struct {
	openai.Provider
}

func (p *dashScopeEmbedding) TextEmbedding(text string) ([]float32, error) {
	return p.TextEmbeddingContext(context.Background(), text)
}

func (p *dashScopeEmbedding) TextEmbeddingContext(ctx context.Context, text string) ([]float32, error) {
	host, err := dashscope.CompatibleBase(p.Host)
	if err != nil {
		return nil, err
	}
	compatible := p.Provider
	compatible.Host = host
	values, err := compatible.TextEmbeddingContext(ctx, text)
	if err != nil {
		return nil, err
	}
	nonzero := false
	for _, value := range values {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return nil, errors.New("DashScope embedding provider returned invalid vector values")
		}
		nonzero = nonzero || value != 0
	}
	if !nonzero {
		return nil, errors.New("DashScope embedding provider returned a zero vector")
	}
	return values, nil
}

func ProbeDashScopeTextEmbedding(ctx context.Context, cfg RuntimeConfig, model string) error {
	p := &dashScopeEmbedding{openai.Provider{Model: model, Host: cfg.Host, SecretKey: cfg.SecretKey}}
	_, err := p.TextEmbeddingContext(ctx, "A sample document.")
	return err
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
	case DASHSCOPE:
		return &dashScopeEmbedding{openai.Provider{Model: model, Host: cfg.Host, SecretKey: cfg.SecretKey}}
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
	return chat.New(name)
}

func ProviderToName(provider ModelProviderInterface) string {
	switch provider.(type) {
	case *dashScopeEmbedding:
		return DASHSCOPE
	case *openai.Provider:
		return OPENAI
	default:
		return ""
	}
}
