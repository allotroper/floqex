package chat

import (
	"encoding/json"
	"strings"
)

// Chat distributes parallel call fragments by index, not by arrival order.
func (s *streamedTurn) chatChunk(data []byte) (bool, error) {
	var event struct {
		Error   any
		Choices []struct {
			Index  int
			Finish string `json:"finish_reason"`
			Delta  struct {
				chatPreview
				Role, Content, Refusal string
				Legacy                 any `json:"function_call"`
				Calls                  []struct {
					Index    *int
					ID, Type string
					Function struct{ Name, Arguments string }
				} `json:"tool_calls"`
			}
		}
	}
	if json.Unmarshal(data, &event) != nil || event.Error != nil || event.Choices == nil || len(event.Choices) > 1 {
		return false, errInvalid
	}
	if len(event.Choices) == 0 { // usage only
		return false, nil
	}
	c := event.Choices[0]
	d := c.Delta
	if c.Index != 0 || d.Refusal != "" || d.Legacy != nil || d.Role != "" && d.Role != "assistant" {
		return false, errInvalid
	}
	for _, part := range d.Calls {
		if part.Index == nil || *part.Index < 0 || *part.Index >= 64 {
			return false, errInvalid
		}
		idx := *part.Index
		for len(s.turn.Calls) <= idx {
			s.turn.Calls = append(s.turn.Calls, Call{})
		}
		call := &s.turn.Calls[idx]
		if call.ID == "" {
			if part.Type != "function" || part.ID == "" || part.Function.Name == "" {
				return false, errInvalid
			}
			call.ID, call.Name = part.ID, part.Function.Name
		} else if part.Type != "" && part.Type != "function" ||
			part.ID != "" && part.ID != call.ID ||
			part.Function.Name != "" && part.Function.Name != call.Name {
			return false, errInvalid
		}
		if len(call.Arguments)+len(part.Function.Arguments) > roundLimit {
			return false, errInvalid
		}
		call.Arguments = append(call.Arguments, part.Function.Arguments...)
	}
	if c.Finish != "" && (len(s.turn.Calls) == 0 && c.Finish != "stop" || len(s.turn.Calls) > 0 && c.Finish != "tool_calls") {
		return false, errIncomplete
	}
	if err := s.emitThinking(d.chatPreview.text()); err != nil {
		return false, err
	}
	return c.Finish != "", s.emit(d.Content)
}

// Responses supplies the full output, including encrypted reasoning and
// function arguments, at response.completed. Never replay its text twice.
type responseStream struct {
	*streamedTurn
	pending map[string]bool
}

func (s *responseStream) chunk(data []byte) (bool, error) {
	var ev struct {
		Type     string
		Error    any
		Delta    json.RawMessage
		ItemID   string `json:"item_id"`
		Item     struct{ ID, Type string }
		Response json.RawMessage
	}
	if json.Unmarshal(data, &ev) != nil || ev.Error != nil || ev.Type == "" {
		return false, errInvalid
	}
	switch ev.Type {
	case "response.reasoning_summary_text.delta":
		var text string
		if s.onThinking != nil && json.Unmarshal(ev.Delta, &text) == nil {
			return false, s.emitThinking(text)
		}
	case "response.output_text.delta":
		var text *string
		if json.Unmarshal(ev.Delta, &text) != nil || text == nil {
			return false, errInvalid
		}
		return false, s.emit(*text)
	case "response.output_item.added", "response.output_item.done", "response.function_call_arguments.delta", "response.function_call_arguments.done":
		if strings.HasPrefix(ev.Type, "response.output_item.") {
			if ev.Item.Type != "function_call" {
				return false, nil
			}
			ev.ItemID = ev.Item.ID
		}
		if s.pending == nil {
			s.pending = map[string]bool{}
		}
		s.pending[ev.ItemID] = true
		if len(s.pending) > 64 {
			return false, errInvalid
		}
	case "response.completed":
		t, err := s.responsesTurn(ev.Response, s.pending)
		if err != nil {
			return false, err
		}
		tail, ok := strings.CutPrefix(t.Text, s.text.String())
		if !ok {
			return false, errInvalid
		}
		s.turn = t
		return true, s.emit(tail)
	case "error", "response.failed", "response.cancelled":
		return false, errUpstream
	case "response.incomplete":
		return false, errIncomplete
	}
	return false, nil
}
