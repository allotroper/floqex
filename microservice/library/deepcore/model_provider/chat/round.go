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

// GenerateRound is deliberately unary. No tool is exposed before a complete
// body, terminal provider status and all calls in the batch have been checked.
func GenerateRound(ctx context.Context, provider string, raw base.ChatGenerateInput, tools []Tool, history []Turn) (Turn, error) {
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
		return Turn{}, ErrRoundInput
	}
	spec, err := p.request(i, false)
	if err != nil {
		return Turn{}, ErrRoundInput
	}
	addRound(provider, spec.body, i.user, tools, history)
	body, err := p.send(ctx, i, spec, false)
	if err != nil {
		return Turn{}, err
	}
	defer body.Close()
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if ctx.Err() != nil {
		return Turn{}, ctx.Err()
	}
	if err != nil || len(data) > limit || !uniqueJSON(data) {
		return Turn{}, errInvalid
	}
	turn, err := decodeRound(provider, data, len(history))
	if err != nil {
		return Turn{}, err
	}
	if !validTurn(turn, seen) {
		return Turn{}, errInvalid
	}
	for _, c := range turn.Calls {
		if !names[c.Name] {
			return Turn{}, errInvalid
		}
	}
	if ctx.Err() != nil {
		return Turn{}, ctx.Err()
	}
	return turn, nil
}
