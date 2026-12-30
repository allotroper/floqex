package chat

import (
	"net/url"

	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/dashscope"
)

func dashscopeCompletionsRequest(i input, stream bool) (request, error) {
	r := openAIRequest(i, "/chat/completions", stream)
	messages := make([]object, 0, 2)
	if i.system != "" {
		messages = append(messages, object{"role": "system", "content": i.system})
	}
	r.body["messages"] = append(messages, object{"role": "user", "content": i.userContent("openai")})
	if i.MaxTokens > 0 {
		r.body["max_tokens"] = i.MaxTokens
	}
	if i.Thinking != nil {
		r.body["enable_thinking"] = *i.Thinking
	}
	i.sampling(r.body)
	return r, nil
}

func (p protocol) normalizeInput(i input) (input, error) {
	if p.name != dashscopeProtocolName {
		return i, nil
	}
	endpoint, err := dashscope.CompatibleBase(i.baseURL.String())
	if err != nil {
		return i, err
	}
	i.baseURL, err = url.Parse(endpoint)
	return i, err
}
