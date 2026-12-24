package chat

import (
	"encoding/json"
	"strings"
)

func responsesRequest(i input, stream bool) (request, error) {
	r := openAIRequest(i, "/responses", stream)
	r.body["input"] = i.user
	if len(i.images) > 0 {
		r.body["input"] = []object{{"role": "user", "content": i.userContent("openai-responses")}}
	}
	r.body["store"] = false
	if i.system != "" {
		r.body["instructions"] = i.system
	}
	if i.MaxTokens > 0 {
		r.body["max_output_tokens"] = i.MaxTokens
	}
	if i.thinking() {
		r.body["reasoning"] = object{"effort": "medium", "summary": "auto"}
	} else if !i.openAIReasoning() {
		i.sampling(r.body)
	}
	return r, nil
}

type responseText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type response struct {
	Status string `json:"status"`
	Error  any    `json:"error"`
	Output []struct {
		Type    string         `json:"type"`
		Content []responseText `json:"content"`
		Summary []responseText `json:"summary"`
	} `json:"output"`
}

// response.completed contains the full output again. Some gateways send only
// that snapshot, others have already sent all text through delta events.
func (r response) finish(out *output) error {
	if r.Error != nil {
		return errUpstream
	}
	if r.Status != "" && r.Status != "completed" {
		return errIncomplete
	}
	var answer, thought strings.Builder
	for _, item := range r.Output {
		switch item.Type {
		case "message":
			for _, part := range item.Content {
				if part.Type == "output_text" {
					answer.WriteString(part.Text)
				}
			}
		case "reasoning":
			for _, part := range item.Summary {
				if part.Type == "summary_text" {
					thought.WriteString(part.Text)
				}
			}
		}
	}
	if out.thought.Len() == 0 {
		if err := out.append(thought.String(), true); err != nil {
			return err
		}
	}
	if answer.Len() == 0 {
		return nil
	}
	tail, ok := strings.CutPrefix(answer.String(), out.answer.String())
	if !ok {
		return errInvalid
	}
	return out.append(tail, false)
}

func decodeResponses(out *output, data []byte, stream bool) (bool, error) {
	if !stream {
		var r response
		if json.Unmarshal(data, &r) != nil {
			return false, errInvalid
		}
		return true, r.finish(out)
	}
	var ev struct {
		Type     string          `json:"type"`
		Delta    json.RawMessage `json:"delta"`
		Response response        `json:"response"`
		Error    any             `json:"error"`
	}
	if json.Unmarshal(data, &ev) != nil || ev.Type == "" {
		return false, errInvalid
	}
	if ev.Error != nil {
		return false, errUpstream
	}
	switch ev.Type {
	case "response.output_text.delta", "response.reasoning_summary_text.delta":
		var text string
		if json.Unmarshal(ev.Delta, &text) != nil {
			return false, errInvalid
		}
		return false, out.append(text, ev.Type == "response.reasoning_summary_text.delta")
	case "response.completed":
		return true, ev.Response.finish(out)
	case "error", "response.failed", "response.cancelled":
		return false, errUpstream
	case "response.incomplete":
		return false, errIncomplete
	}
	return false, nil
}
