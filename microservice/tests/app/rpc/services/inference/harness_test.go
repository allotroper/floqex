package inference_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/allotroper/floqex/microservice/app/rpc/pb/server/inference"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func roundRequest(protocol, host string) *pb.HarnessRoundRequest {
	return &pb.HarnessRoundRequest{
		Model: &pb.ChatGenerateWorkerRequest{Provider: protocol, Host: host, SecretKey: "test-key", Model: "example", SystemPrompt: "rules", UserPrompt: "question"},
		Tools: []*pb.HarnessTool{{Name: "example_tool", Description: "example", Schema: []byte(`{"type":"object","properties":{"n":{"type":"integer"}}}`)}},
	}
}

// Exercise both round trips through the registered server, including an
// assistant message containing only parallel calls for the same function.
func TestHarnessRounds(t *testing.T) {
	client := inferenceClient(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	for _, tc := range []struct {
		provider, path, field, toolMarker, first, second, history string
	}{
		{"openai", "/chat/completions", "messages", "parameters",
			`{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"type":"function","id":"a","function":{"name":"example_tool","arguments":"{\"n\":1}"}},{"type":"function","id":"b","function":{"name":"example_tool","arguments":"{\"n\":2}"}}]},"finish_reason":"tool_calls"}]}`,
			`{"choices":[{"message":{"content":"done"},"finish_reason":"stop"}]}`,
			`[{"role":"system","content":"rules"},{"role":"user","content":"question"},
			{"role":"assistant","content":"","tool_calls":[{"type":"function","id":"a","function":{"name":"example_tool","arguments":"{\"n\":1}"}},{"type":"function","id":"b","function":{"name":"example_tool","arguments":"{\"n\":2}"}}]},
			{"role":"tool","tool_call_id":"a","content":"first"},{"role":"tool","tool_call_id":"b","content":"second"}]`},
		{"openai-responses", "/responses", "input", "parameters",
			`{"status":"completed","output":[{"type":"reasoning","encrypted_content":"opaque"},{"type":"function_call","call_id":"a","id":"fc_a","name":"example_tool","arguments":"{\"n\":1}"},{"type":"function_call","call_id":"b","name":"example_tool","arguments":"{\"n\":2}"}]}`,
			`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"done"}]}]}`,
			`[{"role":"user","content":"question"},{"type":"reasoning","encrypted_content":"opaque","summary":[]},
			{"type":"function_call","call_id":"a","name":"example_tool","arguments":"{\"n\":1}"},{"type":"function_call","call_id":"b","name":"example_tool","arguments":"{\"n\":2}"},
			{"type":"function_call_output","call_id":"a","output":"first"},{"type":"function_call_output","call_id":"b","output":"second"}]`},
		{"anthropic", "/messages", "messages", "input_schema",
			`{"type":"message","stop_reason":"tool_use","content":[{"type":"tool_use","id":"a","name":"example_tool","input":{"n":1}},{"type":"tool_use","id":"b","name":"example_tool","input":{"n":2}}]}`,
			`{"type":"message","stop_reason":"end_turn","content":[{"type":"text","text":"done"}]}`,
			`[{"role":"user","content":"question"},{"role":"assistant","content":[{"type":"tool_use","id":"a","name":"example_tool","input":{"n":1}},{"type":"tool_use","id":"b","name":"example_tool","input":{"n":2}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","content":"first"},{"type":"tool_result","tool_use_id":"b","content":"second"}]}]`},
		{"gemini", "/models/example:generateContent", "contents", "parametersJsonSchema",
			`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"thought":true,"text":"private"},{"functionCall":{"id":"a","name":"example_tool","args":{"n":1}},"thoughtSignature":"signed"},{"functionCall":{"name":"example_tool","args":{"n":2}}}]}}]}`,
			`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"done"}]}}]}`,
			`[{"role":"user","parts":[{"text":"question"}]},
			{"role":"model","parts":[{"functionCall":{"id":"a","name":"example_tool","args":{"n":1}},"thoughtSignature":"signed"},{"functionCall":{"name":"example_tool","args":{"n":2}}}]},
			{"role":"user","parts":[{"functionResponse":{"id":"a","name":"example_tool","response":{"output":"first"}}},{"functionResponse":{"name":"example_tool","response":{"output":"second"}}}]}]`},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]json.RawMessage
				if r.Method != "POST" || r.URL.Path != tc.path || json.NewDecoder(r.Body).Decode(&body) != nil {
					t.Error("wrong provider route or payload")
				}
				if calls.Add(1) == 1 {
					if !strings.Contains(string(body["tools"]), tc.toolMarker) || !strings.Contains(string(body["tools"]), `"name":"example_tool"`) {
						t.Errorf("tool declaration missing: %s", body["tools"])
					}
					io.WriteString(w, tc.first)
					return
				}
				if _, ok := body["tools"]; ok {
					t.Error("historical calls must not grant new tool access")
				}
				var history, want any
				if json.Unmarshal(body[tc.field], &history) != nil || json.Unmarshal([]byte(tc.history), &want) != nil || !reflect.DeepEqual(history, want) {
					t.Errorf("tool results were not paired with their calls: %s", body[tc.field])
				}
				io.WriteString(w, tc.second)
			}))
			defer upstream.Close()
			q := roundRequest(tc.provider, upstream.URL)
			out, err := client.HarnessRound(ctx, q)
			if err != nil || !out.GetDone() || len(out.GetTurn().GetCalls()) != 2 || out.Turn.Text != "" {
				t.Fatalf("first round: %v, %v", out, err)
			}
			a, b := out.Turn.Calls[0], out.Turn.Calls[1]
			if a.Id != "a" || b.Id == a.Id || b.Id == "" || a.Name != "example_tool" || b.Name != "example_tool" || string(a.Arguments) != `{"n":1}` || string(b.Arguments) != `{"n":2}` {
				t.Fatalf("incorrect calls: %v", out.Turn.Calls)
			}
			out.Turn.Results = []string{"first", "second"}
			q.History = []*pb.HarnessTurn{out.Turn}
			q.Tools = nil
			final, err := client.HarnessRound(ctx, q)
			if err != nil || !final.GetDone() || final.GetTurn().GetText() != "done" || len(final.Turn.Calls) != 0 || calls.Load() != 2 {
				t.Fatalf("final round: %v, %v", final, err)
			}
		})
	}
}

func TestHarnessRejectsPartialRound(t *testing.T) {
	client := inferenceClient(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	for _, tc := range []struct{ name, provider, body string }{
		{"missing-finish", "openai", `{"choices":[{"message":{"content":"partial"}}]}`},
		{"truncated", "openai", `{"choices":[{"message":{"content":"partial"},"finish_reason":"length"}]}`},
		{"broken-arguments", "openai", `{"choices":[{"message":{"tool_calls":[{"type":"function","id":"a","function":{"name":"example_tool","arguments":"{"}}]},"finish_reason":"tool_calls"}]}`},
		{"incomplete", "openai-responses", `{"status":"incomplete","output":[{"type":"function_call","call_id":"a","name":"example_tool","arguments":"{}"}]}`},
		{"unknown-tool", "openai-responses", `{"status":"completed","output":[{"type":"function_call","call_id":"a","name":"other","arguments":"{}"}]}`},
		{"missing-id", "openai-responses", `{"status":"completed","output":[{"type":"function_call","id":"item-only","name":"example_tool","arguments":"{}"}]}`},
		{"duplicate-id", "anthropic", `{"type":"message","stop_reason":"tool_use","content":[{"type":"tool_use","id":"a","name":"example_tool","input":{}},{"type":"tool_use","id":"a","name":"example_tool","input":{}}]}`},
		{"ambiguous", "anthropic", `{"type":"message","stop_reason":"tool_use","content":[{"type":"tool_use","id":"a","name":"example_tool","input":{"n":1,"n":2}}]}`},
		{"partial-batch", "anthropic", `{"type":"message","stop_reason":"tool_use","content":[{"type":"tool_use","id":"a","name":"example_tool","input":{}},{"type":"tool_use","id":"b","name":"example_tool","input":null}]}`},
		{"incomplete-args", "gemini", `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"functionCall":{"name":"example_tool","args":[]}}]}}]}`},
		{"blocked", "gemini", `{"candidates":[{"finishReason":"SAFETY","content":{"parts":[{"text":"partial"}]}}]}`},
		{"provider-error", "gemini", `{"error":{"message":"secret echo"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, tc.body) }))
			defer s.Close()
			resp, err := client.HarnessRound(ctx, roundRequest(tc.provider, s.URL))
			if err == nil || resp != nil || strings.Contains(err.Error(), "secret echo") {
				t.Fatalf("invalid turn escaped: %v, %v", resp, err)
			}
		})
	}
	q := roundRequest("openai", "https://unused.invalid")
	q.History = []*pb.HarnessTurn{{Calls: []*pb.HarnessCall{{Id: "a", Name: "example_tool", Arguments: []byte("{}")}}}}
	if _, err := client.HarnessRound(ctx, q); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("unpaired results accepted: %v", err)
	}
}

func TestFileToolCapabilityError(t *testing.T) {
	client := inferenceClient(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		io.WriteString(w, `{"error":{"message":"This model does not support tool calls: private-provider-detail","param":"tools"}}`)
	}))
	defer upstream.Close()
	q := roundRequest("openai", upstream.URL)
	_, err := client.HarnessRound(t.Context(), q)
	if status.Code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "model_tools_unsupported" {
		t.Fatalf("unsafe or ambiguous capability error: %v", err)
	}
}
