package mcpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/library/deepcore/toolargs"
)

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

var toolName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func (c *Client) ListTools(ctx context.Context, endpoint, token string) ([]Tool, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	s, err := c.connect(ctx, endpoint, token)
	if err != nil {
		return nil, err
	}
	defer s.close()
	if err := s.start(ctx); err != nil {
		return nil, err
	}
	return s.list(ctx)
}

func (s *session) list(ctx context.Context) ([]Tool, error) {
	tools := []Tool{}
	names, cursors := map[string]bool{}, map[string]bool{}
	params := map[string]any{}
	for range 16 {
		raw, err := s.request(ctx, "tools/list", params)
		if err != nil {
			return nil, err
		}
		var page struct {
			Tools []struct {
				Name, Description string
				InputSchema       json.RawMessage `json:"inputSchema"`
			}
			NextCursor string
		}
		if json.Unmarshal(raw, &page) != nil || page.Tools == nil || len(tools)+len(page.Tools) > 128 {
			return nil, ErrProtocol
		}
		for _, item := range page.Tools {
			if !toolName.MatchString(item.Name) || names[item.Name] || len(item.Description) > 4096 || strings.ContainsRune(item.Description, 0) ||
				len(item.InputSchema) > 32<<10 || toolargs.Check(item.InputSchema) != nil ||
				!safeObject(item.InputSchema, s.token, true) || echoes(item.Name, s.token) || echoes(item.Description, s.token) {
				return nil, ErrProtocol
			}
			names[item.Name] = true
			tools = append(tools, Tool{Name: item.Name, Description: item.Description, InputSchema: item.InputSchema})
		}
		if page.NextCursor == "" {
			return tools, nil
		}
		if len(page.NextCursor) > 4096 || cursors[page.NextCursor] {
			return nil, ErrProtocol
		}
		cursors[page.NextCursor] = true
		params = map[string]any{"cursor": page.NextCursor}
	}
	return nil, ErrProtocol
}

// CallTool sends a single call. Use CallToolChecked for approved bindings.
func (c *Client) CallTool(ctx context.Context, endpoint, token, name string, arguments json.RawMessage) (string, error) {
	return c.call(ctx, endpoint, token, name, arguments, nil)
}

// CallToolChecked checks the live directory under the acting user's credentials
// on the same pinned connection target and session. No tool arguments are sent
// until the caller has verified the binding and rechecked authorization.
func (c *Client) CallToolChecked(ctx context.Context, endpoint, token, name string, arguments json.RawMessage, beforeCall func([]Tool) error) (string, error) {
	if beforeCall == nil {
		return "", ErrProtocol
	}
	return c.call(ctx, endpoint, token, name, arguments, beforeCall)
}

func (c *Client) call(ctx context.Context, endpoint, token, name string, arguments json.RawMessage, beforeCall func([]Tool) error) (string, error) {
	if !toolName.MatchString(name) || len(arguments) > 32<<10 || !safeObject(arguments, "", false) {
		return "", ErrProtocol
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	s, err := c.connect(ctx, endpoint, token)
	if err != nil {
		return "", err
	}
	s.arguments = arguments
	defer s.close()
	if err := s.start(ctx); err != nil {
		return "", err
	}
	if beforeCall != nil {
		discovery, stop := context.WithTimeout(ctx, 30*time.Second)
		tools, err := s.list(discovery)
		stop()
		if err != nil {
			return "", err
		}
		if err := beforeCall(tools); err != nil {
			return "", err
		}
	}
	raw, err := s.request(ctx, "tools/call", map[string]any{"name": name, "arguments": arguments})
	if err != nil {
		return "", err
	}
	var result struct {
		IsError           bool
		Content           []struct{ Type, Text string }
		StructuredContent json.RawMessage
	}
	if json.Unmarshal(raw, &result) != nil {
		return "", ErrProtocol
	}
	// Do not fetch resource links or pass embedded binary data or metadata
	// to the model. A text representation takes precedence over its duplicate.
	var out strings.Builder
	for _, part := range result.Content {
		if part.Type != "text" || part.Text == "" {
			continue
		}
		if result.IsError && strings.HasPrefix(strings.TrimSpace(part.Text), "{") {
			part.Text = objectMessage([]byte(part.Text))
			if part.Text == "" {
				continue
			}
		}
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		if out.Len()+len(part.Text) > 64<<10 {
			if result.IsError {
				return "", ErrTool
			}
			return "", ErrProtocol
		}
		out.WriteString(part.Text)
	}
	if result.IsError {
		message := out.String()
		if strings.TrimSpace(message) == "" {
			message = objectMessage(result.StructuredContent)
		}
		return "", s.failure(ErrTool, http.StatusOK, nil, message)
	}
	if out.Len() == 0 && len(result.StructuredContent) <= 64<<10 && safeObject(result.StructuredContent, token, false) {
		out.Write(result.StructuredContent)
	}
	text := out.String()
	if strings.TrimSpace(text) == "" || strings.ContainsRune(text, 0) || echoes(text, token) {
		return "", ErrProtocol
	}
	return text, nil
}

func echoes(s, secret string) bool { return secret != "" && strings.Contains(s, secret) }

// Inspect decoded strings, so JSON escapes cannot smuggle a reflected bearer
// token into a catalog or model result. Never map tool arguments into headers.
func safeObject(raw []byte, secret string, schema bool) bool {
	b := bytes.TrimSpace(raw)
	if len(b) == 0 || b[0] != '{' || !utf8.Valid(b) || !json.Valid(b) {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var visit func(int) bool
	visit = func(depth int) bool {
		if depth > 64 {
			return false
		}
		value, err := dec.Token()
		if err != nil {
			return false
		}
		switch value {
		case json.Delim('{'):
			keys := make(map[string]bool)
			for dec.More() {
				token, err := dec.Token()
				key, ok := token.(string)
				if err != nil || !ok || keys[key] || echoes(key, secret) || schema && key == "x-mcp-header" || !visit(depth+1) {
					return false
				}
				keys[key] = true
			}
		case json.Delim('['):
			for dec.More() {
				if !visit(depth + 1) {
					return false
				}
			}
		default:
			s, _ := value.(string)
			return !echoes(s, secret)
		}
		_, err = dec.Token()
		return err == nil
	}
	return visit(0)
}
