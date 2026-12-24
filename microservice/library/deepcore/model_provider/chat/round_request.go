package chat

import "fmt"

// addRound extends the same native endpoints and settings as text generation.
// Historical outputs are tool results only, never fresh system instructions.
func addRound(provider string, body object, tools []Tool, history []Turn) {
	defs := make([]object, 0, len(tools))
	for _, t := range tools {
		f := object{"name": t.Name, "description": t.Description}
		switch provider {
		case "openai":
			f["parameters"] = t.Schema
			f = object{"type": "function", "function": f}
		case "openai-responses":
			f["type"], f["parameters"], f["strict"] = "function", t.Schema, false
		case "anthropic":
			f["input_schema"] = t.Schema
		case "gemini":
			f["parametersJsonSchema"] = t.Schema
		}
		defs = append(defs, f)
	}
	if len(defs) != 0 {
		if provider == "gemini" {
			defs = []object{{"functionDeclarations": defs}}
		}
		body["tools"] = defs
	}
	switch provider {
	case "openai":
		messages := body["messages"].([]object)
		for _, h := range history {
			assistant := object{"role": "assistant", "content": h.Text}
			var calls []object
			for _, c := range h.Calls {
				calls = append(calls, object{"type": "function", "id": c.ID, "function": object{"name": c.Name, "arguments": string(c.Arguments)}})
			}
			if len(calls) > 0 {
				assistant["tool_calls"] = calls
			}
			messages = append(messages, assistant)
			for j, c := range h.Calls {
				messages = append(messages, object{"role": "tool", "tool_call_id": c.ID, "content": h.Results[j]})
			}
		}
		body["messages"] = messages
	case "openai-responses":
		// No previous_response_id: a resumed run must work with store=false.
		body["include"] = []string{"reasoning.encrypted_content"}
		// Preserve structured input_image blocks created by responsesRequest.
		items, ok := body["input"].([]object)
		if !ok {
			items = []object{{"role": "user", "content": body["input"]}}
		}
		for _, h := range history {
			for _, opaque := range h.EncryptedReasoning {
				items = append(items, object{"type": "reasoning", "encrypted_content": opaque, "summary": []object{}})
			}
			if h.Text != "" {
				items = append(items, object{"role": "assistant", "content": h.Text})
			}
			for _, c := range h.Calls {
				items = append(items, object{"type": "function_call", "call_id": c.ID, "name": c.Name, "arguments": string(c.Arguments)})
			}
			for j, c := range h.Calls {
				items = append(items, object{"type": "function_call_output", "call_id": c.ID, "output": h.Results[j]})
			}
		}
		body["input"] = items
	case "anthropic":
		messages := body["messages"].([]object)
		for _, h := range history {
			var calls, results []object
			if h.Text != "" {
				calls = append(calls, object{"type": "text", "text": h.Text})
			}
			for j, c := range h.Calls {
				calls = append(calls, object{"type": "tool_use", "id": c.ID, "name": c.Name, "input": c.Arguments})
				results = append(results, object{"type": "tool_result", "tool_use_id": c.ID, "content": h.Results[j]})
			}
			messages = append(messages, object{"role": "assistant", "content": calls})
			if len(results) > 0 {
				messages = append(messages, object{"role": "user", "content": results})
			}
		}
		body["messages"] = messages
	case "gemini":
		messages := body["contents"].([]object)
		for round, h := range history {
			var calls, results []object
			if h.Text != "" {
				calls = append(calls, object{"text": h.Text})
			}
			for j, c := range h.Calls {
				fn := object{"name": c.Name, "args": c.Arguments}
				reply := object{"name": c.Name, "response": object{"output": h.Results[j]}}
				if c.ID != geminiLocalID(round, j) {
					fn["id"], reply["id"] = c.ID, c.ID
				}
				part := object{"functionCall": fn}
				if c.Signature != "" {
					part["thoughtSignature"] = c.Signature
				}
				calls = append(calls, part)
				results = append(results, object{"functionResponse": reply})
			}
			messages = append(messages, object{"role": "model", "parts": calls})
			if len(results) > 0 {
				messages = append(messages, object{"role": "user", "parts": results})
			}
		}
		body["contents"] = messages
	}
}

// Older Gemini responses identify parallel functions by their position.
// Persist that position as an ID locally without inventing a provider ID.
func geminiLocalID(round, index int) string {
	return fmt.Sprintf("floqex-gemini-%d-%d", round, index)
}
