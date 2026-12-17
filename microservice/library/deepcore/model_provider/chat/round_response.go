package chat

import (
	"encoding/json"
	"strings"
)

func decodeRound(provider string, data []byte, round int) (Turn, error) {
	switch provider {
	case "openai":
		return chatTurn(data)
	case "openai-responses":
		return responsesTurn(data)
	case "anthropic":
		return anthropicTurn(data)
	case "gemini":
		return geminiTurn(data, round)
	default:
		return Turn{}, errInvalid
	}
}

func chatTurn(data []byte) (Turn, error) {
	var resp struct {
		Error   any
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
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
	return t, nil
}

func responsesTurn(data []byte) (Turn, error) {
	var resp struct {
		Error      any
		Status     string
		Incomplete any `json:"incomplete_details"`
		Output     []struct {
			Type, Status, Name, Arguments, Role string
			CallID                              string `json:"call_id"`
			Encrypted                           string `json:"encrypted_content"`
			Content                             []responseText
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
	t.Text = text.String()
	return t, nil
}

func anthropicTurn(data []byte) (Turn, error) {
	var resp struct {
		Type, Role string
		Error      any
		Stop       string `json:"stop_reason"`
		Content    []struct {
			ID, Type, Text, Name string
			Input                json.RawMessage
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

func geminiTurn(data []byte, round int) (Turn, error) {
	var resp struct {
		Error          any
		PromptFeedback struct{ BlockReason string }
		Candidates     []struct {
			FinishReason string
			Content      struct {
				Role  string
				Parts []struct {
					Text             *string
					Thought          bool
					ThoughtSignature string
					FunctionCall     *struct {
						ID, Name string
						Args     json.RawMessage
					}
				}
			}
		}
	}
	if json.Unmarshal(data, &resp) != nil || resp.Error != nil || resp.PromptFeedback.BlockReason != "" || len(resp.Candidates) != 1 {
		return Turn{}, errInvalid
	}
	c := resp.Candidates[0]
	if c.FinishReason != "STOP" || c.Content.Role != "" && c.Content.Role != "model" {
		return Turn{}, errIncomplete
	}
	var t Turn
	var text strings.Builder
	for _, part := range c.Content.Parts {
		if part.FunctionCall != nil {
			if part.Text != nil || part.Thought {
				return Turn{}, errInvalid
			}
			fn := part.FunctionCall
			id := fn.ID
			if id == "" {
				id = geminiLocalID(round, len(t.Calls))
			}
			t.Calls = append(t.Calls, Call{ID: id, Name: fn.Name, Arguments: fn.Args, Signature: part.ThoughtSignature})
		} else if part.Text == nil {
			return Turn{}, errInvalid
		} else if !part.Thought {
			text.WriteString(*part.Text)
		}
	}
	t.Text = text.String()
	return t, nil
}
