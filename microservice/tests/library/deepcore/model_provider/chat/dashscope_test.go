package chat_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/chat"
)

func TestDashScopeChat(t *testing.T) {
	for _, tc := range []struct {
		name, host, config string
		stream             bool
		harness            bool
	}{
		{name: "unary", host: "/relay/api/v1", config: `{"max_tokens":50,"enable_thinking":false}`},
		{name: "stream", host: "/relay/compatible-mode/v1", config: `{"max_tokens":50,"enable_thinking":false}`, stream: true},
		{name: "thinking unary", host: "/relay", config: `{"max_tokens":50,"enable_thinking":true}`},
		{name: "harness tools", host: "/relay/", config: `{"max_tokens":50,"enable_thinking":false}`, harness: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Messages  []map[string]any `json:"messages"`
					Tools     []map[string]any `json:"tools"`
					Stream    bool             `json:"stream"`
					MaxTokens int              `json:"max_tokens"`
					Thinking  *bool            `json:"enable_thinking"`
					Template  map[string]any   `json:"chat_template_kwargs"`
				}
				thinking := tc.name == "thinking unary"
				if r.URL.Path != "/relay/compatible-mode/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture" ||
					json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Messages) == 0 ||
					body.MaxTokens != 50 || body.Thinking == nil || *body.Thinking != thinking ||
					body.Stream != (tc.stream || thinking) || body.Template != nil {
					t.Error("invalid DashScope compatible chat request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if tc.harness {
					if len(body.Tools) != 1 || body.Tools[0]["type"] != "function" {
						t.Error("invalid DashScope tool declarations")
					}
					fmt.Fprint(w, `{"choices":[{"message":{"tool_calls":[{"type":"function","id":"call_1","function":{"name":"lookup","arguments":"{\"value\":1}"}}]},"finish_reason":"tool_calls"}]}`)
					return
				}
				if body.Stream {
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ready\"},\"finish_reason\":\"stop\"}]}\n\n")
					return
				}
				fmt.Fprint(w, `{"choices":[{"message":{"content":"ready"},"finish_reason":"stop"}]}`)
			}))
			defer model.Close()
			in := base.ChatGenerateInput{Host: model.URL + tc.host, Model: "qwen3", SecretKey: "fixture", UserPrompt: "hello", ModelConfigs: tc.config}
			if tc.harness {
				tools := []chat.Tool{{Name: "lookup", Schema: json.RawMessage(`{"type":"object"}`)}}
				turn, err := chat.GenerateRound(t.Context(), "dashscope", in, tools, nil)
				if err != nil || len(turn.Calls) != 1 || turn.Calls[0].Name != "lookup" {
					t.Fatalf("unexpected Harness tool result: %+v %v", turn, err)
				}
				return
			}
			provider, err := chat.New("dashscope")
			if err != nil {
				t.Fatal(err)
			}
			var answer string
			if tc.stream {
				var streamed string
				answer, _, err = provider.ChatGenerateStream(t.Context(), in, func(delta string) error { streamed += delta; return nil }, nil)
				if streamed != "ready" {
					t.Fatalf("unexpected streamed output: %q", streamed)
				}
			} else {
				answer, _, err = provider.ChatGenerate(t.Context(), in)
			}
			if err != nil || answer != "ready" {
				t.Fatalf("unexpected answer %q: %v", answer, err)
			}
		})
	}
}
