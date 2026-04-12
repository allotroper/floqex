package openai

import (
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
)

type OpenAIProvider struct {
	base.BaseProvider
}

func (p *OpenAIProvider) GetConfig() map[string]interface{} {
	return base.FlatMap(p)
}

func (p *OpenAIProvider) GetCredential() map[string]interface{} {
	return base.FlatMap(p, constant.CREDENTIAL)
}

func (p *OpenAIProvider) GetModel() map[string]interface{} {
	return base.FlatMap(p, constant.MODEL)
}
