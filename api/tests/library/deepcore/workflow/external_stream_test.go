package workflow_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/external"
	svc "github.com/allotroper/floqex/api/app/services/workflow"
)

type answerSink struct {
	id, conversation string
	chunks           []string
	writeErr         error
}

func (s *answerSink) Start(id, conversation string) error {
	if id == "" || s.id != "" || conversation != "123" {
		return errors.New("incorrect start event")
	}
	s.id, s.conversation = id, conversation
	return nil
}

func (s *answerSink) Delta(text string) error {
	if s.id == "" {
		return errors.New("delta before start")
	}
	s.chunks = append(s.chunks, text)
	return s.writeErr
}

func TestExternalWorkflowModelStream(t *testing.T) {
	f := setupSkillWorkflow(t)
	const graph = `{"nodes":[
		{"slug":"start","id":"11111111","stream":true},
		{"slug":"llm","id":"aabbccdd","provider_config":{"provider_id":"1","model_id":"2"},
		 "user_prompt":"{{11111111.text}}","model_params":{"enable_thinking":true}},
		{"slug":"output_message","id":"bbbbbbbb","inputs":{"data":[{"name":"output","value":"回答 {{aabbccdd.answer}}!"}]}}
	],"edges":[]}`
	publish := func(raw string) {
		t.Helper()
		if _, err := svc.SaveAppWorkflow(f.app, "51", json.RawMessage(raw)); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.PublishAppWorkflow(f.app, "51"); err != nil {
			t.Fatal(err)
		}
	}
	publish(graph)
	p := apikey.Principal{KeyID: "100", WorkspaceID: "42", AppMode: "workflow", AppIDs: []string{"50"}}
	call := func(q string, stream *answerSink) (external.Answer, error) {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		return external.Run(ctx, f.db, p, "50", external.Request{Query: q, ConversationID: "123"}, stream)
	}
	sink := &answerSink{}
	v, err := call("user", sink)
	if err != nil || v.Status != "succeeded" || v.RunID != sink.id || v.Answer != "回答 hello!" || !slices.Equal(sink.chunks, []string{"回答 hel", "lo", "!"}) {
		t.Fatalf("expected only answer deltas and final suffix, got %#v, %v", sink, err)
	}
	sink = &answerSink{}
	if v, err = call("trailing-error", sink); !errors.Is(err, external.ErrRun) || v.Answer != "" || !slices.Equal(sink.chunks, []string{"回答 hel"}) {
		t.Fatalf("partial response became final: %#v, %v", sink, err)
	}
	disconnected := errors.New("disconnected")
	if _, err = call("cancel", &answerSink{writeErr: disconnected}); !errors.Is(err, disconnected) {
		t.Fatalf("failed write did not stop model: %v", err)
	}
	// The model runs before routing. Its only output is on a branch that
	// the intent node will skip. No intermediate text may reach the client.
	const pending = `{"nodes":[
		{"slug":"start","id":"11111111","stream":true},
		{"slug":"llm","id":"aabbccdd","provider_config":{"provider_id":"1","model_id":"2"},"user_prompt":"{{11111111.text}}"},
		{"slug":"intent_recognition","id":"cccccccc","provider_config":{"provider_id":"1","model_id":"2"},
		 "inputs":{"data":[{"name":"query","value":"intent"}]},
		 "intent_matching":[{"intent":"match","node_id":"target"},{"intent":"other","node_id":"bbbbbbbb"}]},
		{"slug":"llm","id":"target","provider_config":{"provider_id":"1","model_id":"2"},"user_prompt":"user"},
		{"slug":"output_message","id":"bbbbbbbb","inputs":{"data":[{"name":"output","value":"{{aabbccdd.answer}}"}]}}
	],"edges":[{"from_node_id":"aabbccdd","to_node_id":"cccccccc"},
		{"from_node_id":"cccccccc","to_node_id":"target"},{"from_node_id":"cccccccc","to_node_id":"bbbbbbbb"}]}`
	publish(pending)
	sink = &answerSink{}
	if _, err = call("user", sink); !errors.Is(err, external.ErrRun) || len(sink.chunks) != 0 {
		t.Fatalf("unselected output was previewed: %#v, %v", sink, err)
	}
	publish(strings.Replace(graph, `"stream":true`, `"stream":false`, 1))
	sink = &answerSink{}
	v, err = call("user", sink)
	if err != nil || v.Answer != "回答 hello!" || sink.id != "" || len(sink.chunks) != 0 {
		t.Fatalf("expected final answer only, got %#v, %v", sink, err)
	}
}
