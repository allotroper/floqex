package inference_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Gate the rest of each stream on the first client Recv. A buffered answer
// split into artificial chunks cannot pass this round trip.
func TestHarnessRoundStream(t *testing.T) {
	client := inferenceClient(t)
	for _, tc := range []struct {
		provider, path string
		first, last    []string
	}{
		{"openai", "/chat/completions", []string{
			`{"choices":[{"delta":{"role":"assistant","reasoning_content":"secret"}}]}`,
			`{"choices":[{"delta":{"content":"首"}}]}`,
		}, []string{
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"example_tool","arguments":"{\"n\":"}},{"index":1,"id":"b","type":"function","function":{"name":"example_tool","arguments":"{"}}]}}]}`,
			`{"choices":[{"delta":{"content":"尾","tool_calls":[{"index":1,"function":{"arguments":"\"n\":2}"}},{"index":0,"function":{"arguments":"1}"}}]}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
			`[DONE]`,
		}},
		{"openai-responses", "/responses", []string{
			`{"type":"response.reasoning_summary_text.delta","delta":"secret"}`,
			`{"type":"response.output_text.delta","delta":"首"}`,
		}, []string{
			`{"type":"response.output_text.delta","delta":"尾"}`,
			`{"type":"response.output_item.added","output_index":2,"item":{"type":"function_call","id":"fc_a","call_id":"a","name":"example_tool","arguments":""}}`,
			`{"type":"response.function_call_arguments.delta","item_id":"fc_a","output_index":2,"delta":"{\"n\":"}`,
			`{"type":"response.function_call_arguments.delta","item_id":"fc_a","output_index":2,"delta":"1}"}`,
			`{"type":"response.completed","response":{"status":"completed","output":[{"type":"reasoning","encrypted_content":"opaque"},{"type":"message","content":[{"type":"output_text","text":"首尾"}]},{"type":"function_call","id":"fc_a","call_id":"a","name":"example_tool","arguments":"{\"n\":1}"},{"type":"function_call","call_id":"b","name":"example_tool","arguments":"{\"n\":2}"}]}}`,
		}},
		{"anthropic", "/messages", []string{
			`{"type":"message_start","message":{"role":"assistant"}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"secret"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"opaque"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"首"}}`,
		}, []string{
			`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"尾"}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"a","name":"example_tool","input":{}}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"n\":"}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"1}"}}`,
			`{"type":"content_block_stop","index":2}`,
			`{"type":"content_block_start","index":3,"content_block":{"type":"tool_use","id":"b","name":"example_tool","input":{"n":2}}}`,
			`{"type":"content_block_stop","index":3}`,
			`{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`,
			`{"type":"message_stop"}`,
		}},
		{"gemini", "/models/example:streamGenerateContent?alt=sse", []string{
			`{"candidates":[{"content":{"parts":[{"thought":true,"text":"secret"},{"text":"首"}]}}]}`,
		}, []string{
			`{"candidates":[{"content":{"parts":[{"text":"尾"},{"functionCall":{"name":"example_tool","args":{"n":1}},"thoughtSignature":"signed"}]}}]}`,
			`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"example_tool","args":{"n":2}}}]},"finishReason":"STOP"}]}`,
		}},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			gate := make(chan struct{})
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload map[string]json.RawMessage
				if r.URL.RequestURI() != tc.path || r.Header.Get("Accept") != "text/event-stream" || json.NewDecoder(r.Body).Decode(&payload) != nil ||
					!strings.Contains(string(payload["tools"]), "example_tool") || tc.provider != "gemini" && string(payload["stream"]) != "true" {
					t.Error("wrong streaming request")
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				writeEvents(w, tc.first...)
				select {
				case <-gate:
				case <-r.Context().Done():
					return
				case <-t.Context().Done():
					return
				}
				writeEvents(w, tc.last...)
			}))
			defer upstream.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			stream, err := client.HarnessRoundStream(ctx, roundRequest(tc.provider, upstream.URL))
			if err != nil {
				t.Fatal(err)
			}
			for i, want := range []string{"首", "尾"} {
				frame, err := stream.Recv()
				if err != nil || frame.Done || frame.Turn != nil || frame.TextDelta != want {
					t.Fatalf("unexpected public chunk #%d: %v", i, err)
				}
				if i == 0 {
					close(gate)
				}
			}
			end, err := stream.Recv()
			if err != nil || !end.Done || end.TextDelta != "" || end.Turn == nil || end.Turn.Text != "首尾" || len(end.Turn.Calls) != 2 {
				t.Fatalf("missing complete turn: %v", err)
			}
			a, b := end.Turn.Calls[0], end.Turn.Calls[1]
			if a.Name != "example_tool" || b.Name != a.Name || string(a.Arguments) != `{"n":1}` || string(b.Arguments) != `{"n":2}` {
				t.Fatal("corrupt parallel arguments")
			}
			if tc.provider == "gemini" {
				if a.Id != "floqex-gemini-0-0" || b.Id != "floqex-gemini-0-1" || a.Signature != "signed" {
					t.Fatal("lost Gemini signature or call identity")
				}
			} else if a.Id != "a" || b.Id != "b" {
				t.Fatal("wrong call IDs")
			}
			if tc.provider == "openai-responses" && strings.Join(end.Turn.EncryptedReasoning, ",") != "opaque" {
				t.Fatal("lost opaque reasoning")
			}
			if _, err := stream.Recv(); err != io.EOF {
				t.Fatalf("stream continued after terminal frame: %v", err)
			}
		})
	}
	t.Run("tool-only-followup", func(t *testing.T) {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var data struct {
				Tools    []json.RawMessage
				Messages []struct{ Role, Content string }
			}
			if json.NewDecoder(r.Body).Decode(&data) != nil || len(data.Messages) < 2 {
				t.Error("invalid model payload")
				return
			}
			if len(data.Tools) != 0 {
				writeEvents(w, `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"example_tool","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`, "[DONE]")
				return
			}
			last := data.Messages[len(data.Messages)-1]
			if last.Role != "tool" || last.Content != "checked" {
				t.Error("lost historical tool result")
			}
			writeEvents(w, `{"choices":[{"delta":{"content":"done"}}]}`, `{"choices":[{"delta":{},"finish_reason":"stop"}]}`, "[DONE]")
		}))
		defer s.Close()
		req := roundRequest("openai", s.URL)
		first, err := client.HarnessRoundStream(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		calls, err := first.Recv()
		if err != nil || !calls.Done || calls.TextDelta != "" || calls.GetTurn().GetText() != "" || len(calls.GetTurn().GetCalls()) != 1 {
			t.Fatal("expected a single tool-only turn", err)
		}
		if _, err := first.Recv(); err != io.EOF {
			t.Fatal("incomplete first stream", err)
		}
		calls.Turn.Results = []string{"checked"}
		req.Tools = nil
		req.History = append(req.History, calls.Turn)
		second, err := client.HarnessRoundStream(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		delta, err := second.Recv()
		if err != nil || delta.TextDelta != "done" || delta.Done || delta.Turn != nil {
			t.Fatal("invalid followup text", err)
		}
		final, err := second.Recv()
		if err != nil || !final.Done || final.GetTurn().GetText() != delta.TextDelta || len(final.Turn.Calls) != 0 {
			t.Fatal("followup result missing", err)
		}
		if _, err := second.Recv(); err != io.EOF {
			t.Fatal("incomplete second stream", err)
		}
	})
	t.Run("complete-json", func(t *testing.T) {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, ` {"choices":[{"message":{"content":"complete"},"finish_reason":"stop"}]}`)
		}))
		defer s.Close()
		stream, err := client.HarnessRoundStream(t.Context(), roundRequest("openai", s.URL))
		if err != nil {
			t.Fatal(err)
		}
		frame, err := stream.Recv()
		if err != nil || !frame.Done || frame.TextDelta != "" || frame.GetTurn().GetText() != "complete" {
			t.Fatal("JSON fallback not delivered as one turn", err)
		}
		if _, err := stream.Recv(); err != io.EOF {
			t.Fatal("extra JSON fallback frame", err)
		}
	})
}

func writeEvents(w http.ResponseWriter, events ...string) {
	for _, data := range events {
		fmt.Fprintf(w, "data: %s\n\n", data)
	}
	w.(http.Flusher).Flush()
}

func TestHarnessStreamCancellation(t *testing.T) {
	client := inferenceClient(t)
	closed := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(closed)
		writeEvents(w, `{"choices":[{"delta":{"content":"first"}}]}`)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
			t.Error("upstream not canceled")
		}
	}))
	defer s.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	stream, err := client.HarnessRoundStream(ctx, roundRequest("openai", s.URL))
	if err != nil {
		t.Fatal(err)
	}
	frame, err := stream.Recv()
	if err != nil || frame.Done || frame.TextDelta != "first" {
		t.Fatal("missing first text", err)
	}
	cancel()
	if _, err = stream.Recv(); status.Code(err) != codes.Canceled {
		t.Fatal("cancellation did not terminate stream", err)
	}
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("outbound request leaked")
	}
}

func TestHarnessStreamRejectsPartial(t *testing.T) {
	client := inferenceClient(t)
	const chatText = `{"choices":[{"delta":{"content":"visible"}}]}`
	const chatCall = `{"choices":[{"delta":{"tool_calls":[{"index":0,"type":"function","id":"a","function":{"name":"example_tool","arguments":"{\"n\":1}"}}]}}]}`
	const chatEnd = `{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`
	const toolStart = `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"a","name":"example_tool","input":{}}}`
	const toolStop = `{"type":"content_block_stop","index":0}`
	const toolReason = `{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`
	const msgStop = `{"type":"message_stop"}`
	const responseText = `{"type":"response.output_text.delta","delta":"visible"}`
	const responseEnd = `{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"visible"}]}]}}`
	for _, tc := range []struct {
		name, provider string
		events         []string
	}{
		{"unexpected-eof", "openai", []string{chatText}},
		{"bad-json", "openai", []string{chatText, `{"choices":`, "[DONE]"}},
		{"duplicate-field", "openai", []string{`{"choices":[{"delta":{"content":"secret","content":"visible"}}]}`, "[DONE]"}},
		{"rejected-finish", "openai", []string{chatText, `{"choices":[{"finish_reason":"length"}]}`, "[DONE]"}},
		{"missing-tool-finish", "openai", []string{chatCall, "[DONE]"}},
		{"wrong-finish", "openai", []string{chatCall, `{"choices":[{"finish_reason":"stop"}]}`}},
		{"partial-batch", "openai", []string{chatCall, `{"choices":[{"delta":{"tool_calls":[{"index":1,"type":"function","id":"b","function":{"name":"example_tool","arguments":"{"}}]}}]}`, chatEnd}},
		{"index-gap", "openai", []string{strings.Replace(chatCall, `"index":0`, `"index":1`, 1), chatEnd}},
		{"changed-id", "openai", []string{chatCall, `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"other","function":{"arguments":""}}]}}]}`, chatEnd}},
		{"unauthorized", "openai", []string{strings.Replace(chatCall, "example_tool", "unavailable", 1), chatEnd}},
		{"upstream-error", "openai", []string{chatText, `{"error":{"message":"secret"}}`}},
		{"responses-cutoff", "openai-responses", []string{responseText, `{"type":"response.incomplete"}`}},
		{"responses-mismatch", "openai-responses", []string{responseText, strings.Replace(responseEnd, "visible", "different", 1)}},
		{"responses-lost-tool", "openai-responses", []string{responseText, `{"type":"response.function_call_arguments.delta","item_id":"fc_a","delta":"secret"}`, responseEnd}},
		{"responses-invalid-call", "openai-responses", []string{`{"type":"response.completed","response":{"status":"completed","output":[{"type":"function_call","call_id":"a","name":"example_tool","arguments":"{"}]}}`}},
		{"unclosed-block", "anthropic", []string{toolStart, toolReason, msgStop}},
		{"missing-stop", "anthropic", []string{toolStart, toolStop, toolReason}},
		{"wrong-block", "anthropic", []string{toolStart, `{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{}"}}`, toolStop, toolReason, msgStop}},
		{"partial-arguments", "anthropic", []string{toolStart, `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{"}}`, toolStop, toolReason, msgStop}},
		{"hidden-block", "anthropic", []string{toolStart, `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"secret"}}`, toolStop, toolReason, msgStop}},
		{"safety", "gemini", []string{`{"candidates":[{"finishReason":"SAFETY","content":{"parts":[{"text":"secret"}]}}]}`}},
		{"gemini-partial", "gemini", []string{`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"functionCall":{"name":"example_tool","args":{},"willContinue":true}}]}}]}`}},
		{"gemini-thought-only", "gemini", []string{`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"secret","thought":true}]}}]}`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeEvents(w, tc.events...)
			}))
			defer s.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			stream, err := client.HarnessRoundStream(ctx, roundRequest(tc.provider, s.URL))
			if err != nil {
				t.Fatal(err)
			}
			for {
				frame, err := stream.Recv()
				if err != nil {
					if err == io.EOF || strings.Contains(err.Error(), "secret") || status.Code(err) == codes.DeadlineExceeded || status.Code(err) == codes.Unimplemented {
						t.Fatal("failed to reject invalid stream safely", status.Code(err))
					}
					break
				}
				if frame.Done || frame.Turn != nil || frame.TextDelta != "visible" {
					t.Fatal("exposed invalid or private output")
				}
			}
		})
	}
}
