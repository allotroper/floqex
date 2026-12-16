package chat

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode"
)

func geminiRequest(i input, stream bool) (request, error) {
	model := strings.TrimPrefix(i.model, "models/")
	if model == "" || model == "." || model == ".." || strings.ContainsAny(model, "/\\?#%") || strings.IndexFunc(model, unicode.IsSpace) >= 0 {
		return request{}, errors.New("invalid Gemini model ID")
	}
	action := ":generateContent"
	if stream {
		action = ":streamGenerateContent?alt=sse"
	}
	r := request{
		path: "/models/" + url.PathEscape(model) + action, headers: http.Header{"X-Goog-Api-Key": {i.key}},
		body: object{"contents": []object{{"role": "user", "parts": []object{{"text": i.user}}}}},
	}
	if i.system != "" {
		r.body["systemInstruction"] = object{"parts": []object{{"text": i.system}}}
	}
	cfg := object{}
	if i.Temperature != nil {
		cfg["temperature"] = *i.Temperature
	}
	if i.TopP != nil {
		cfg["topP"] = *i.TopP
	}
	if i.MaxTokens > 0 {
		cfg["maxOutputTokens"] = i.MaxTokens
	}
	if i.thinking() {
		cfg["thinkingConfig"] = object{"includeThoughts": true}
	}
	if len(cfg) > 0 {
		r.body["generationConfig"] = cfg
	}
	return r, nil
}

func decodeGemini(out *output, data []byte, stream bool) (bool, error) {
	var result struct {
		Error    any `json:"error"`
		Feedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text    string `json:"text"`
					Thought bool   `json:"thought"`
				} `json:"parts"`
			} `json:"content"`
			FinishReason string `json:"finishReason"`
		} `json:"candidates"`
	}
	if json.Unmarshal(data, &result) != nil {
		return false, errInvalid
	}
	if result.Error != nil || result.Feedback.BlockReason != "" {
		return false, errUpstream
	}
	if len(result.Candidates) == 0 {
		return false, errInvalid
	}
	c := result.Candidates[0]
	if c.FinishReason != "" && c.FinishReason != "STOP" {
		return false, errIncomplete
	}
	for _, part := range c.Content.Parts {
		if err := out.append(part.Text, part.Thought); err != nil {
			return false, err
		}
	}
	return !stream || c.FinishReason == "STOP", nil
}
