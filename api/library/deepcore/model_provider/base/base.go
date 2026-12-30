package base

import (
	"encoding/json"
	"maps"

	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
)

type Credential struct {
	Host      string `json:"host"`
	SecretKey string `json:"secret_key"`
}

type Model struct {
	Name           string `json:"model_name"`
	Type           string `json:"model_type"`
	SupportsVision *bool  `json:"supports_vision,omitempty"`
	Dimension      int    `json:"dimension,omitempty"`
}

type BaseProvider struct {
	Credential
	Model
}

func (p *BaseProvider) GetConfig() map[string]any {
	cfg := p.GetCredential()
	maps.Copy(cfg, p.GetModel())
	return cfg
}

func (p *BaseProvider) GetCredential() map[string]any {
	return map[string]any{"host": p.Host, "secret_key": p.SecretKey}
}

func (p *BaseProvider) GetModel() map[string]any {
	model := map[string]any{"model_name": p.Name, "model_type": p.Type}
	if p.Type == constant.LLM {
		model["supports_vision"] = p.SupportsVision != nil && *p.SupportsVision
	}
	if p.Type == constant.MultimodalEmbedding {
		model["dimension"] = p.Dimension
	}
	return model
}

// ChatParams keeps omitted sampling options distinct from explicit zeroes
// across graph persistence, cloning, and RPC dispatch.
type ChatParams struct {
	Temperature    *float32 `json:"temperature,omitempty"`
	MaxTokens      int      `json:"max_tokens,omitempty"`
	TopP           *float32 `json:"top_p,omitempty"`
	EnableThinking bool     `json:"enable_thinking"`
}

func DefaultChatParams() ChatParams {
	return ChatParams{Temperature: new(float32(0.7)), MaxTokens: 4096, TopP: new(float32(1))}
}

func MergeModelConfigs(configs json.RawMessage, params ChatParams) (string, error) {
	var cfg map[string]any
	if len(configs) > 0 {
		if err := json.Unmarshal(configs, &cfg); err != nil {
			return "", err
		}
	}
	if cfg == nil {
		cfg = make(map[string]any)
	}
	if params.MaxTokens != 0 {
		cfg["max_tokens"] = params.MaxTokens
	}
	if params.Temperature != nil {
		cfg["temperature"] = *params.Temperature
	}
	if params.TopP != nil {
		cfg["top_p"] = *params.TopP
	}
	cfg["enable_thinking"] = params.EnableThinking
	data, err := json.Marshal(cfg)
	return string(data), err
}
