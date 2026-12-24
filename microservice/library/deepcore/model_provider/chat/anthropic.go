package chat

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
)

// Match the family and version, not a suffix such as the 5 in 4-5.
var adaptiveClaude = regexp.MustCompile(`(?i)(^|/)claude-[a-z]+-(4[.-][6-9]|[5-9])([.-]|$)`)

func messagesRequest(i input, stream bool) (request, error) {
	if i.MaxTokens == 0 {
		i.MaxTokens = 4096
	}
	r := request{
		path:    "/messages",
		headers: http.Header{"X-Api-Key": {i.key}, "Anthropic-Version": {"2023-06-01"}},
		body:    object{"model": i.model, "max_tokens": i.MaxTokens, "messages": []object{{"role": "user", "content": i.userContent("anthropic")}}},
	}
	if i.system != "" {
		r.body["system"] = i.system
	}
	if stream {
		r.body["stream"] = true
	}
	adaptive := adaptiveClaude.MatchString(i.model)
	switch {
	case adaptive && i.thinking():
		r.body["thinking"] = object{"type": "adaptive"}
	case i.thinking():
		if i.MaxTokens <= 1024 {
			return request{}, errors.New("manual thinking requires max_tokens above 1024")
		}
		r.body["thinking"] = object{"type": "enabled", "budget_tokens": 1024}
	case !adaptive:
		// Claude accepts at most one sampling control. Treat top_p=1 as
		// the node default, keeping temperature (including explicit zero).
		if i.TopP != nil && (*i.TopP != 1 || i.Temperature == nil) {
			r.body["top_p"] = *i.TopP
		} else if i.Temperature != nil {
			r.body["temperature"] = *i.Temperature
		}
	}
	return r, nil
}

type messageBlock struct {
	Type       string `json:"type"`
	Text       string `json:"text"`
	Thinking   string `json:"thinking"`
	StopReason string `json:"stop_reason"`
}

func (b messageBlock) emit(out *output) error {
	switch b.Type {
	case "text", "text_delta":
		return out.append(b.Text, false)
	case "thinking", "thinking_delta":
		return out.append(b.Thinking, true)
	}
	return nil
}

func decodeMessages(out *output, data []byte, stream bool) (bool, error) {
	var msg struct {
		Type       string         `json:"type"`
		Error      any            `json:"error"`
		Content    []messageBlock `json:"content"`
		Block      messageBlock   `json:"content_block"`
		Delta      messageBlock   `json:"delta"`
		StopReason string         `json:"stop_reason"`
	}
	if json.Unmarshal(data, &msg) != nil {
		return false, errInvalid
	}
	if msg.Type == "error" || msg.Error != nil {
		return false, errUpstream
	}
	stop := msg.StopReason
	if stream && msg.Type == "message_delta" {
		stop = msg.Delta.StopReason
	}
	if stop != "" && stop != "end_turn" && stop != "stop_sequence" {
		return false, errIncomplete
	}
	if !stream {
		for _, b := range msg.Content {
			if err := b.emit(out); err != nil {
				return false, err
			}
		}
		return true, nil
	}
	switch msg.Type {
	case "content_block_start":
		return false, msg.Block.emit(out)
	case "content_block_delta":
		return false, msg.Delta.emit(out)
	case "message_stop":
		return true, nil
	case "":
		return false, errInvalid
	}
	return false, nil
}
