package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/base"
)

func openAIRequest(i input, path string, stream bool) request {
	r := request{path: path, headers: http.Header{"Authorization": {"Bearer " + i.key}}, body: object{"model": i.model}}
	if stream {
		r.body["stream"] = true
	}
	return r
}

// Reasoning models reject the sampling parameters set by default on LLM nodes.
func (i input) openAIReasoning() bool {
	name := strings.ToLower(i.model)
	for _, prefix := range []string{"o1", "o3", "o4", "gpt-5", "gpt-6"} {
		if name == prefix || strings.HasPrefix(name, prefix+"-") || strings.HasPrefix(name, prefix+".") {
			return true
		}
	}
	return false
}

func (i input) sampling(body object) {
	if i.Temperature != nil {
		body["temperature"] = *i.Temperature
	}
	if i.TopP != nil {
		body["top_p"] = *i.TopP
	}
}

func completionsRequest(i input, stream bool) (request, error) {
	r := openAIRequest(i, "/chat/completions", stream)
	messages := make([]object, 0, 2)
	if i.system != "" {
		messages = append(messages, object{"role": "system", "content": i.system})
	}
	r.body["messages"] = append(messages, object{"role": "user", "content": i.userContent("openai")})
	// Preserve the existing custom Chat gateway contract, including an
	// explicit false. The official OpenAI endpoint rejects these extensions.
	standard := strings.EqualFold(i.baseURL.Hostname(), "api.openai.com") || strings.HasPrefix(strings.ToLower(i.model), "gpt-") || i.openAIReasoning()
	if i.MaxTokens > 0 {
		if standard {
			r.body["max_completion_tokens"] = i.MaxTokens
		} else {
			r.body["max_tokens"] = i.MaxTokens
		}
	}
	if standard && i.thinking() {
		r.body["reasoning_effort"] = "medium"
	}
	if !standard && i.Thinking != nil {
		r.body["enable_thinking"] = *i.Thinking
		r.body["chat_template_kwargs"] = object{"enable_thinking": *i.Thinking}
	}
	if !i.openAIReasoning() && !(standard && i.thinking()) {
		i.sampling(r.body)
	}
	return r, nil
}

type completionText struct {
	Content   string `json:"content"`
	Reasoning string `json:"reasoning_content"`
}

func decodeCompletions(out *output, data []byte, stream bool) (bool, error) {
	if stream && string(bytes.TrimSpace(data)) == "[DONE]" {
		return true, nil
	}
	var resp struct {
		Error   any `json:"error"`
		Choices []struct {
			Message      completionText `json:"message"`
			Delta        completionText `json:"delta"`
			FinishReason string         `json:"finish_reason"`
		} `json:"choices"`
	}
	if json.Unmarshal(data, &resp) != nil {
		return false, errInvalid
	}
	if resp.Error != nil {
		return false, errUpstream
	}
	if len(resp.Choices) == 0 {
		if stream && resp.Choices != nil {
			return false, nil
		} // usage only
		return false, errInvalid
	}
	choice := resp.Choices[0]
	if choice.FinishReason == "length" {
		return false, ErrOutputLimit
	}
	if choice.FinishReason != "" && choice.FinishReason != "stop" {
		return false, errIncomplete
	}
	text := choice.Message
	if stream {
		text = choice.Delta
	}
	if err := out.append(text.Reasoning, true); err != nil {
		return false, err
	}
	return !stream || choice.FinishReason == "stop", out.append(text.Content, false)
}

// Completions preserves the chat methods on openai.Provider.
type Completions struct{}

func (Completions) ChatGenerate(ctx context.Context, in base.ChatGenerateInput) (string, string, error) {
	return protocols["openai"].ChatGenerate(ctx, in)
}

func (Completions) ChatGenerateStream(ctx context.Context, in base.ChatGenerateInput, onText, onThought func(string) error) (string, string, error) {
	return protocols["openai"].ChatGenerateStream(ctx, in, onText, onThought)
}
