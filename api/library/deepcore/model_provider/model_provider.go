package model_provider

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode"

	"github.com/allotroper/floqex/api/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
)

type Provider interface {
	Validate(base string) error
	GetConfig() map[string]any
	GetCredential() map[string]any
	GetModel() map[string]any
}

// Keep the allowed model types aligned with each protocol's runtime adapters.
var protocols = []struct {
	name       string
	modelTypes []string
}{
	{constant.OPENAI, []string{constant.LLM, constant.TextEmbedding, constant.Reranker}},
	{constant.OPENAI_RESPONSES, []string{constant.LLM}},
	{constant.ANTHROPIC, []string{constant.LLM}},
	{constant.GEMINI, []string{constant.LLM}},
	{constant.DASHSCOPE, ProviderTypes()},
}

func ProviderTypes() []string {
	return []string{constant.LLM, constant.TextEmbedding, constant.Reranker, constant.MultimodalEmbedding, constant.MultimodalReranker}
}

func ProviderNames() []string {
	names := make([]string, 0, len(protocols))
	for _, protocol := range protocols {
		names = append(names, protocol.name)
	}
	return names
}

func SupportsModelType(name, modelType string) bool {
	for _, protocol := range protocols {
		if name == protocol.name {
			return slices.Contains(protocol.modelTypes, modelType)
		}
	}
	return false
}

func Plates(section string) map[string]map[string][]string {
	result := make(map[string]map[string][]string, len(protocols))
	for _, protocol := range protocols {
		switch section {
		case constant.CREDENTIAL:
			result[protocol.name] = map[string][]string{"host": {"url"}, "secret_key": {"string"}}
		case constant.MODEL:
			fields := map[string][]string{"model_name": {"string"}, "model_type": {"provider_type"}}
			if slices.Contains(protocol.modelTypes, constant.LLM) {
				fields["supports_vision"] = []string{"boolean"}
			}
			if protocol.name == constant.DASHSCOPE {
				fields["dimension"] = []string{"integer"}
			}
			result[protocol.name] = fields
		}
	}
	return result
}

type Configuration struct {
	base.BaseProvider
	protocol string
}

func Register(name string, data *json.RawMessage) (*Configuration, error) {
	if !slices.Contains(ProviderNames(), name) {
		return nil, errors.New("不支持的模型供应协议")
	}
	cfg := &Configuration{protocol: name}
	if data != nil {
		if err := json.Unmarshal(*data, &cfg.BaseProvider); err != nil {
			return nil, errors.New("模型供应配置格式错误")
		}
	}
	return cfg, nil
}

func (p *Configuration) Validate(section string) error {
	if err := p.BaseProvider.Validate(section); err != nil {
		return err
	}
	if section == constant.MODEL {
		if p.Type == constant.MultimodalEmbedding && p.Dimension == 0 {
			p.Dimension = 2560
		}
		return ValidateModel(p.protocol, p.Model)
	}
	return nil
}

// ValidateModel also applies when switching protocols with existing models.
func ValidateModel(protocol string, model base.Model) error {
	if !SupportsModelType(protocol, model.Type) {
		return errors.New("该协议不支持此模型类型")
	}
	if model.SupportsVision != nil && *model.SupportsVision && model.Type != constant.LLM {
		return errors.New("只有语言模型可以开启图片输入")
	}
	if model.Type == constant.MultimodalEmbedding {
		if model.Dimension < 1 || model.Dimension > 4096 {
			return errors.New("多模态向量维度须为 1 至 4096 的整数")
		}
		if model.Name == "qwen3-vl-embedding" && !slices.Contains([]int{256, 512, 768, 1024, 1536, 2048, 2560}, model.Dimension) {
			return errors.New("qwen3-vl-embedding 支持 256、512、768、1024、1536、2048 或 2560 维")
		}
	} else if model.Dimension != 0 {
		return errors.New("只有多模态向量模型可以配置维度")
	}
	if protocol == constant.GEMINI {
		// Gemini places the model ID in a single path segment.
		id := strings.TrimPrefix(model.Name, "models/")
		if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\?#%") || strings.IndexFunc(id, unicode.IsSpace) >= 0 {
			return errors.New("Gemini 模型名称需为单个模型 ID，可带 models/ 前缀")
		}
	}
	return nil
}
