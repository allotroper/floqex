package chat

import "encoding/json"

type messagesStream struct {
	*streamedTurn
	block, stop string
	index       int
	initial     json.RawMessage
}

func (s *messagesStream) chunk(data []byte) (bool, error) {
	var ev struct {
		Type    string
		Error   any
		Index   int
		Message struct {
			Role  string
			Error any
		}
		Block struct {
			ID, Name, Type, Text, Thinking string
			Input                          json.RawMessage
		} `json:"content_block"`
		Delta struct {
			Type, Text, Thinking string
			Partial              *string `json:"partial_json"`
			Stop                 string  `json:"stop_reason"`
		}
	}
	if json.Unmarshal(data, &ev) != nil || ev.Error != nil {
		return false, errInvalid
	}
	if ev.Type == "ping" {
		return false, nil
	}
	if s.stop != "" && ev.Type != "message_stop" {
		return false, errInvalid
	}
	switch ev.Type {
	case "message_start":
		if s.block != "" || s.index != 0 || ev.Message.Error != nil || ev.Message.Role != "" && ev.Message.Role != "assistant" {
			return false, errInvalid
		}
	case "content_block_start":
		if s.block != "" || s.index != ev.Index {
			return false, errInvalid
		}
		s.block = ev.Block.Type
		switch s.block {
		case "text":
			return false, s.emit(ev.Block.Text)
		case "thinking":
			return false, s.emitThinking(ev.Block.Thinking)
		case "redacted_thinking":
		case "tool_use":
			s.turn.Calls = append(s.turn.Calls, Call{ID: ev.Block.ID, Name: ev.Block.Name})
			s.initial = ev.Block.Input
		default:
			return false, errInvalid
		}
	case "content_block_delta":
		if s.index != ev.Index {
			return false, errInvalid
		}
		switch ev.Delta.Type {
		case "text_delta":
			if s.block != "text" {
				return false, errInvalid
			}
			return false, s.emit(ev.Delta.Text)
		case "thinking_delta", "signature_delta":
			if s.block != "thinking" {
				return false, errInvalid
			}
			if ev.Delta.Type == "thinking_delta" {
				return false, s.emitThinking(ev.Delta.Thinking)
			}
		case "input_json_delta":
			if s.block != "tool_use" || ev.Delta.Partial == nil {
				return false, errInvalid
			}
			call := &s.turn.Calls[len(s.turn.Calls)-1]
			if len(call.Arguments)+len(*ev.Delta.Partial) > roundLimit {
				return false, errInvalid
			}
			call.Arguments = append(call.Arguments, (*ev.Delta.Partial)...)
		default:
			return false, errInvalid
		}
	case "content_block_stop":
		if s.block == "" || s.index != ev.Index {
			return false, errInvalid
		}
		if s.block == "tool_use" {
			call := &s.turn.Calls[len(s.turn.Calls)-1]
			if len(call.Arguments) == 0 {
				call.Arguments = s.initial
			} else if s.initial != nil {
				// Streaming tool input starts with an empty object. Do not
				// overwrite any existing argument with streamed fragments.
				var initial object
				if json.Unmarshal(s.initial, &initial) != nil || initial == nil || len(initial) != 0 {
					return false, errInvalid
				}
			}
			s.initial = nil
		}
		s.index++
		s.block = ""
	case "message_delta":
		if s.block != "" {
			return false, errIncomplete
		}
		s.stop = ev.Delta.Stop
	case "message_stop":
		if s.block != "" || len(s.turn.Calls) > 0 && s.stop != "tool_use" || len(s.turn.Calls) == 0 && s.stop != "end_turn" && s.stop != "stop_sequence" {
			return false, errIncomplete
		}
		return true, nil
	default:
		return false, errInvalid
	}
	return false, nil
}
