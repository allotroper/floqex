package openai

import (
	"encoding/json"
	"strings"

	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/base"
	"github.com/sashabaranov/go-openai"
)

type requestCustomizer func(req *openai.ChatCompletionRequest, input base.ChatGenerateInput, isStream bool) (any, bool)

func registeredRequestCustomizers() []requestCustomizer {
	return []requestCustomizer{
		enableThinkingTopLevelCustomizer,
	}
}

func buildRequestPayload(req *openai.ChatCompletionRequest, input base.ChatGenerateInput, isStream bool) (any, bool) {
	for _, customizer := range registeredRequestCustomizers() {
		if payload, useRaw := customizer(req, input, isStream); useRaw && payload != nil {
			return payload, true
		}
	}
	return req, false
}

func enableThinkingTopLevelCustomizer(req *openai.ChatCompletionRequest, input base.ChatGenerateInput, isStream bool) (any, bool) {
	enable, ok := readEnableThinkingFromModelConfigs(input.ModelConfigs)
	if !ok {
		return nil, false
	}
	data, err := json.Marshal(req)
	if err != nil {
		return nil, false
	}
	var payload map[string]any
	if err = json.Unmarshal(data, &payload); err != nil {
		return nil, false
	}
	payload["enable_thinking"] = enable
	if isStream {
		payload["stream"] = true
	}
	return payload, true
}

func readEnableThinkingFromModelConfigs(modelConfigs string) (bool, bool) {
	cfg := strings.TrimSpace(modelConfigs)
	if cfg == "" || cfg == "null" {
		return false, false
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(cfg), &raw); err != nil {
		return false, false
	}
	return readEnableThinking(raw)
}
