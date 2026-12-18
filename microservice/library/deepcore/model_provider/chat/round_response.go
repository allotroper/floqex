package chat

import (
	"encoding/json"
	"strings"
)

func (s *streamedTurn) decodeRound(provider string, data []byte, round int) (Turn, error) {
	switch provider {
	case "openai":
		return s.chatTurn(data)
	case "openai-responses":
		return s.responsesTurn(data, nil)
	case "anthropic":
		return s.anthropicTurn(data)
	case "gemini":
		t, done, err := s.geminiChunk(data, round, 0)
		if err == nil && !done {
			return Turn{}, errIncomplete
		}
		return t, err
	default:
		return Turn{}, errInvalid
	}
}

// Some compatible gateways send both names for one fragment. Accept only
// their string values, never structured metadata or reasoning details.
type chatPreview struct {
	ContentPreview any `json:"reasoning_content"`
	Reasoning      any `json:"reasoning"`
}

func (p chatPreview) text() string {
	if text, _ := p.ContentPreview.(string); text != "" {
		return text
	}
	text, _ := p.Reasoning.(string)
	return text
}

func (s *streamedTurn) chatTurn(data []byte) (Turn, error) {
	var resp struct {
		Error   any
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				chatPreview
				Role, Content, Refusal string
				Legacy                 any `json:"function_call"`
				Calls                  []struct {
					ID, Type string
					Function struct{ Name, Arguments string }
				} `json:"tool_calls"`
			}
		}
	}
	if json.Unmarshal(data, &resp) != nil || resp.Error != nil || len(resp.Choices) != 1 {
		return Turn{}, errInvalid
	}
	c := resp.Choices[0]
	m := c.Message
	if m.Refusal != "" || m.Legacy != nil || m.Role != "" && m.Role != "assistant" {
		return Turn{}, errInvalid
	}
	if len(m.Calls) > 0 && c.Finish != "tool_calls" || len(m.Calls) == 0 && c.Finish != "stop" {
		return Turn{}, errIncomplete
	}
	t := Turn{Text: m.Content}
	for _, call := range m.Calls {
		if call.Type != "function" {
			return Turn{}, errInvalid
		}
		t.Calls = append(t.Calls, Call{ID: call.ID, Name: call.Function.Name, Arguments: json.RawMessage(call.Function.Arguments)})
	}
	return t, s.emitThinking(m.chatPreview.text())
}

// The final snapshot must account for each function item seen in the stream.
// Item IDs differ from call IDs used for tool results in subsequent turns.
func (s *streamedTurn) responsesTurn(data []byte, pending map[string]bool) (Turn, error) {
	var resp struct {
		Error      any
		Status     string
		Incomplete any `json:"incomplete_details"`
		Output     []struct {
			ID, Type, Status, Name, Arguments, Role string
			CallID                                  string `json:"call_id"`
			Encrypted                               string `json:"encrypted_content"`
			Content                                 []responseText
			Summary                                 json.RawMessage
		}
	}
	if json.Unmarshal(data, &resp) != nil || resp.Error != nil {
		return Turn{}, errInvalid
	}
	if resp.Status != "completed" || resp.Incomplete != nil {
		return Turn{}, errIncomplete
	}
	var t Turn
	var text strings.Builder
	for _, item := range resp.Output {
		if item.Status != "" && item.Status != "completed" {
			return Turn{}, errIncomplete
		}
		switch item.Type {
		case "function_call":
			delete(pending, item.ID)
			delete(pending, "") // Some compatible providers omit the item ID.
			t.Calls = append(t.Calls, Call{ID: item.CallID, Name: item.Name, Arguments: json.RawMessage(item.Arguments)})
		case "message":
			if item.Role != "" && item.Role != "assistant" {
				return Turn{}, errInvalid
			}
			for _, part := range item.Content {
				if part.Type != "output_text" {
					return Turn{}, errInvalid
				}
				text.WriteString(part.Text)
			}
		case "reasoning":
			if item.Encrypted != "" {
				t.EncryptedReasoning = append(t.EncryptedReasoning, item.Encrypted)
			}
		default:
			return Turn{}, errInvalid
		}
	}
	if len(pending) != 0 {
		return Turn{}, errIncomplete
	}
	// Compatible providers may supply only the final summary. Never repeat
	// one that was already forwarded from a delta.
	if s.onThinking != nil && s.thinkingBytes == 0 {
		for _, item := range resp.Output {
			var summary []responseText
			if item.Type != "reasoning" || json.Unmarshal(item.Summary, &summary) != nil {
				continue
			}
			for _, part := range summary {
				if part.Type != "summary_text" {
					continue
				}
				if err := s.emitThinking(part.Text); err != nil {
					return Turn{}, err
				}
			}
		}
	}
	t.Text = text.String()
	return t, nil
}

func (s *streamedTurn) anthropicTurn(data []byte) (Turn, error) {
	var resp struct {
		Type, Role string
		Error      any
		Stop       string `json:"stop_reason"`
		Content    []struct {
			ID, Type, Text, Name, Thinking string
			Input                          json.RawMessage
		}
	}
	if json.Unmarshal(data, &resp) != nil || resp.Error != nil || resp.Type != "message" || resp.Role != "" && resp.Role != "assistant" {
		return Turn{}, errInvalid
	}
	var t Turn
	var text strings.Builder
	for _, part := range resp.Content {
		switch part.Type {
		case "text":
			text.WriteString(part.Text)
		case "thinking":
			if err := s.emitThinking(part.Thinking); err != nil {
				return Turn{}, err
			}
		case "redacted_thinking":
			continue
		case "tool_use":
			t.Calls = append(t.Calls, Call{ID: part.ID, Name: part.Name, Arguments: part.Input})
		default:
			return Turn{}, errInvalid
		}
	}
	if len(t.Calls) > 0 && resp.Stop != "tool_use" || len(t.Calls) == 0 && resp.Stop != "end_turn" && resp.Stop != "stop_sequence" {
		return Turn{}, errIncomplete
	}
	t.Text = text.String()
	return t, nil
}

// Gemini streams complete functionCall parts when partial argument streaming
// is not requested. Assign local IDs across all chunks in the same turn.
func (s *streamedTurn) geminiChunk(data []byte, round, offset int) (Turn, bool, error) {
	var resp struct {
		Error          any
		PromptFeedback struct{ BlockReason string }
		Candidates     []struct {
			Index        int
			FinishReason string
			Content      struct {
				Role  string
				Parts []struct {
					Text             *string
					Thought          bool
					ThoughtSignature string
					FunctionCall     *struct {
						ID, Name     string
						Args         json.RawMessage
						PartialArgs  json.RawMessage
						WillContinue bool
					}
				}
			}
		}
	}
	if json.Unmarshal(data, &resp) != nil || resp.Error != nil || resp.PromptFeedback.BlockReason != "" || len(resp.Candidates) != 1 {
		return Turn{}, false, errInvalid
	}
	c := resp.Candidates[0]
	if c.Index != 0 || c.FinishReason != "" && c.FinishReason != "STOP" || c.Content.Role != "" && c.Content.Role != "model" {
		return Turn{}, false, errIncomplete
	}
	var t Turn
	var text strings.Builder
	for _, part := range c.Content.Parts {
		if part.FunctionCall != nil {
			fn := part.FunctionCall
			if part.Text != nil || part.Thought || fn.WillContinue || fn.PartialArgs != nil {
				return Turn{}, false, errInvalid
			}
			id := fn.ID
			if id == "" {
				id = geminiLocalID(round, offset+len(t.Calls))
			}
			t.Calls = append(t.Calls, Call{ID: id, Name: fn.Name, Arguments: fn.Args, Signature: part.ThoughtSignature})
		} else if part.Text == nil {
			return Turn{}, false, errInvalid
		} else if part.Thought {
			if err := s.emitThinking(*part.Text); err != nil {
				return Turn{}, false, err
			}
		} else if s.onText != nil && s.onThinking != nil {
			// Interleaved answer and thought parts must preserve their order.
			if err := s.emit(*part.Text); err != nil {
				return Turn{}, false, err
			}
		} else {
			text.WriteString(*part.Text)
		}
	}
	t.Text = text.String()
	return t, c.FinishReason == "STOP", nil
}
