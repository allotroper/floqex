// Package harnessmodel executes one complete model turn. The caller persists
// the returned calls and authorizes each one separately before running tools.
package harnessmodel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/api/library/grpc"
	"gorm.io/gorm"
)

type Request struct {
	WorkspaceID, ProviderID, ModelID, System, Query string
	ModelParams                                     base.ChatParams  `json:"model_params,omitzero"`
	Images                                          []*pb.ImageInput `json:"-"`
	Tools                                           []Tool
	History                                         []Turn
}

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
}

type Turn struct {
	Text               string   `json:"text"`
	Calls              []Call   `json:"calls,omitempty"`
	Results            []string `json:"results,omitempty"`
	EncryptedReasoning []string `json:"encrypted_reasoning,omitempty"`
}

type Call struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
	Signature string          `json:"signature,omitempty"`
}

var (
	ErrInvalid     = errors.New("invalid harness model turn")
	ErrUnavailable = errors.New("harness model unavailable")
	toolName       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,63}$`)
)

func object(data []byte) bool {
	data = bytes.TrimSpace(data)
	return len(data) > 0 && data[0] == '{' && utf8.Valid(data) && json.Valid(data)
}

func validCall(seen map[string]bool, call Call) bool {
	if call.ID == "" || len(call.ID) > 256 || seen[call.ID] || strings.IndexFunc(call.ID, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 ||
		!toolName.MatchString(call.Name) || !object(call.Arguments) {
		return false
	}
	seen[call.ID] = true
	return true
}

func Generate(ctx context.Context, db *gorm.DB, req Request) (Turn, error) {
	return generate(ctx, db, req, nil, nil)
}

// GenerateStream reports provisional public text in order. Calls and opaque
// provider state belong only to a complete, validated turn.
func GenerateStream(ctx context.Context, db *gorm.DB, req Request, onText func(string) error) (Turn, error) {
	return GenerateStreamWithThinking(ctx, db, req, onText, nil)
}

// GenerateStreamWithThinking optionally receives provider-visible progress.
// Progress is never included in the returned turn or subsequent requests.
func GenerateStreamWithThinking(ctx context.Context, db *gorm.DB, req Request, onText, onThinking func(string) error) (Turn, error) {
	if onText == nil {
		onText = func(string) error { return nil }
	}
	return generate(ctx, db, req, onText, onThinking)
}

func generate(ctx context.Context, db *gorm.DB, req Request, onText, onThinking func(string) error) (Turn, error) {
	if err := ctx.Err(); err != nil {
		return Turn{}, err
	}
	if (strings.TrimSpace(req.Query) == "" && len(req.Images) == 0) || len(req.Tools) > 128 || len(req.History) > 128 {
		return Turn{}, ErrInvalid
	}
	wire := &pb.HarnessRoundRequest{IncludeThinking: onThinking != nil}
	names, seen := map[string]bool{}, map[string]bool{}
	for _, tool := range req.Tools {
		if !toolName.MatchString(tool.Name) || names[tool.Name] || !object(tool.Schema) {
			return Turn{}, ErrInvalid
		}
		names[tool.Name] = true
		wire.Tools = append(wire.Tools, &pb.HarnessTool{Name: tool.Name, Description: tool.Description, Schema: tool.Schema})
	}
	for _, h := range req.History {
		if len(h.Calls) != len(h.Results) || len(h.Calls) > 64 || len(h.Calls) == 0 && strings.TrimSpace(h.Text) == "" {
			return Turn{}, ErrInvalid
		}
		t := &pb.HarnessTurn{Text: h.Text, Results: h.Results, EncryptedReasoning: h.EncryptedReasoning}
		for index, c := range h.Calls {
			if h.Results[index] == "" || !validCall(seen, c) {
				return Turn{}, ErrInvalid
			}
			t.Calls = append(t.Calls, &pb.HarnessCall{Id: c.ID, Name: c.Name, Arguments: c.Arguments, Signature: c.Signature})
		}
		wire.History = append(wire.History, t)
	}
	model, err := provider.NewChatRequestDB(ctx, db, req.WorkspaceID, req.ProviderID, req.ModelID, req.ModelParams)
	if ctx.Err() != nil {
		return Turn{}, ctx.Err()
	}
	if err != nil || grpc.Connection == nil {
		return Turn{}, ErrUnavailable
	}
	model.SystemPrompt, model.UserPrompt, model.Images = req.System, req.Query, req.Images
	wire.Model = model
	if err := provider.CheckVisionRequest(model, wire); err != nil {
		return Turn{}, err
	}
	resp, err := receiveRound(ctx, pb.NewInferenceServiceClient(grpc.Connection), wire, onText, onThinking)
	if ctx.Err() != nil {
		return Turn{}, ctx.Err()
	}
	if err != nil {
		return Turn{}, err
	}
	t := resp.GetTurn()
	if !resp.GetDone() || resp.GetTextDelta() != "" || resp.GetThinkingDelta() != "" || t == nil ||
		len(t.Results) != 0 || len(t.Calls) > 64 || len(t.Calls) == 0 && strings.TrimSpace(t.Text) == "" {
		return Turn{}, ErrInvalid
	}
	out := Turn{Text: t.Text, EncryptedReasoning: t.EncryptedReasoning}
	for _, c := range t.Calls {
		call := Call{ID: c.GetId(), Name: c.GetName(), Arguments: c.GetArguments(), Signature: c.GetSignature()}
		if !names[call.Name] || !validCall(seen, call) {
			return Turn{}, ErrInvalid
		}
		out.Calls = append(out.Calls, call)
	}
	return out, nil
}
