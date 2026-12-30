package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/base"
)

type Tool struct {
	Name, Description string
	Schema            json.RawMessage
}

type Call struct {
	ID, Name  string
	Arguments json.RawMessage
	Signature string
}

type Turn struct {
	Text               string
	Calls              []Call
	Results            []string
	EncryptedReasoning []string
}

const roundLimit = 4 << 20

var (
	ErrRoundInput = errors.New("invalid harness request")
	toolName      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,63}$`)
)

// A repeated key could change the authorized target between JSON decoders.
// Reject ambiguous provider messages and encoded argument objects in full.
func uniqueJSON(raw []byte) bool {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value func(int) bool
	value = func(depth int) bool {
		if depth > 64 {
			return false
		}
		t, err := d.Token()
		if err != nil {
			return false
		}
		switch t {
		case json.Delim('{'):
			names := map[string]bool{}
			for d.More() {
				k, err := d.Token()
				name, ok := k.(string)
				if err != nil || !ok || names[name] || !value(depth+1) {
					return false
				}
				names[name] = true
			}
		case json.Delim('['):
			for d.More() {
				if !value(depth + 1) {
					return false
				}
			}
		default:
			return true
		}
		_, err = d.Token()
		return err == nil
	}
	return value(0)
}

func validObject(data json.RawMessage) bool {
	data = bytes.TrimSpace(data)
	return len(data) > 0 && data[0] == '{' && uniqueJSON(data)
}

func validTurn(t Turn, seen map[string]bool) bool {
	if len(t.Calls) > 64 || len(t.Calls) == 0 && strings.TrimSpace(t.Text) == "" {
		return false
	}
	for _, c := range t.Calls {
		if c.ID == "" || len(c.ID) > 256 || seen[c.ID] || strings.IndexFunc(c.ID, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 ||
			!toolName.MatchString(c.Name) || !validObject(c.Arguments) {
			return false
		}
		seen[c.ID] = true
	}
	return true
}

// GenerateRound preserves the non-streaming wire format for unary callers.
func GenerateRound(ctx context.Context, provider string, raw base.ChatGenerateInput, tools []Tool, history []Turn) (Turn, error) {
	return GenerateRoundStream(ctx, provider, raw, tools, history, nil)
}

// GenerateRoundStream emits only public text while the provider is running.
// Calls are returned together after the entire batch passes the same checks as
// a unary response. A nil callback requests a non-streaming provider response.
func GenerateRoundStream(ctx context.Context, provider string, raw base.ChatGenerateInput, tools []Tool, history []Turn, onText func(string) error) (Turn, error) {
	return GenerateRoundWithPreviews(ctx, provider, raw, tools, history, onText, nil)
}

// GenerateRoundWithPreviews forwards provider-supplied summaries separately.
// Previews are never part of a Turn, its tool calls, or subsequent history.
func GenerateRoundWithPreviews(ctx context.Context, provider string, raw base.ChatGenerateInput, tools []Tool, history []Turn, onText, onThinking func(string) error) (Turn, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	p, ok := protocols[provider]
	if !ok || len(tools) > 128 || len(history) > 128 {
		return Turn{}, ErrRoundInput
	}
	names, seen := map[string]bool{}, map[string]bool{}
	for _, t := range tools {
		if !toolName.MatchString(t.Name) || names[t.Name] || !validObject(t.Schema) {
			return Turn{}, ErrRoundInput
		}
		names[t.Name] = true
	}
	for _, h := range history {
		if len(h.Calls) != len(h.Results) || !validTurn(h, seen) {
			return Turn{}, ErrRoundInput
		}
		for _, result := range h.Results {
			if result == "" {
				return Turn{}, ErrRoundInput
			}
		}
	}
	i, err := parseInput(raw)
	if err != nil {
		if errors.Is(err, ErrImageLimit) {
			return Turn{}, err
		}
		return Turn{}, ErrRoundInput
	}
	stream := onText != nil
	if provider == "dashscope" {
		provider = "openai"
		if !stream && i.thinking() {
			stream = true
			onText = func(string) error { return nil }
		}
	}
	body, err := p.open(ctx, i, stream, func(body object) {
		addRound(provider, body, tools, history)
	})
	if err != nil {
		return Turn{}, err
	}
	defer body.Close()
	turn, err := readRound(body, provider, len(history), onText, onThinking)
	if ctx.Err() != nil {
		return Turn{}, ctx.Err()
	}
	if err != nil {
		return Turn{}, err
	}
	if !validTurn(turn, seen) {
		return Turn{}, errInvalid
	}
	size := len(turn.Text)
	for _, c := range turn.Calls {
		if !names[c.Name] {
			return Turn{}, errInvalid
		}
		size += len(c.ID) + len(c.Name) + len(c.Arguments) + len(c.Signature)
	}
	for _, opaque := range turn.EncryptedReasoning {
		size += len(opaque)
	}
	if size > roundLimit {
		return Turn{}, errInvalid
	}
	if ctx.Err() != nil {
		return Turn{}, ctx.Err()
	}
	return turn, nil
}

func (s *streamedTurn) readCompleteRound(body io.Reader, provider string, round int) (Turn, error) {
	data, err := io.ReadAll(io.LimitReader(body, roundLimit+1))
	if err != nil || len(data) > roundLimit || !uniqueJSON(data) {
		return Turn{}, errInvalid
	}
	return s.decodeRound(provider, data, round)
}
