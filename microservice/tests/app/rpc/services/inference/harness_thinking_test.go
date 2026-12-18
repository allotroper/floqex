package inference_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestHarnessThinkingDeltas(t *testing.T) {
	client := inferenceClient(t)
	for _, tc := range []struct {
		provider    string
		first, last []string
	}{
		{"openai", []string{
			`{"choices":[{"delta":{"reasoning_content":"甲","reasoning":"duplicate","reasoning_details":[{"text":"hidden"}]}}]}`,
		}, []string{
			`{"choices":[{"delta":{"reasoning":{"private":"hidden"}}}]}`,
			`{"choices":[{"delta":{"reasoning":"乙","content":"答"},"finish_reason":"stop"}]}`,
		}},
		{"openai-responses", []string{
			`{"type":"response.reasoning_text.delta","delta":"hidden"}`,
			`{"type":"response.reasoning_summary_text.delta","delta":"甲"}`,
		}, []string{
			`{"type":"response.reasoning_summary_text.delta","delta":"乙"}`,
			`{"type":"response.reasoning_summary_text.done","text":"甲乙"}`,
			`{"type":"response.output_text.delta","delta":"答"}`,
			`{"type":"response.completed","response":{"status":"completed","output":[{"type":"reasoning","encrypted_content":"opaque","summary":[{"type":"summary_text","text":"甲乙"}]},{"type":"message","content":[{"type":"output_text","text":"答"}]}]}}`,
		}},
		{"anthropic", []string{
			`{"type":"content_block_start","index":0,"content_block":{"type":"redacted_thinking","data":"hidden","thinking":"hidden"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"thinking","thinking":"甲"}}`,
		}, []string{
			`{"type":"content_block_delta","index":1,"delta":{"type":"thinking_delta","thinking":"乙"}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"signature_delta","signature":"opaque","thinking":"hidden"}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"content_block_start","index":2,"content_block":{"type":"text","text":"答"}}`,
			`{"type":"content_block_stop","index":2}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`,
			`{"type":"message_stop"}`,
		}},
		{"gemini", []string{
			`{"candidates":[{"content":{"parts":[{"thought":true,"text":"甲","thoughtSignature":"hidden"}]}}]}`,
		}, []string{
			`{"candidates":[{"content":{"parts":[{"thought":true,"text":"乙"},{"text":"答","thoughtSignature":"hidden"}]},"finishReason":"STOP"}]}`,
		}},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			gate := make(chan struct{})
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				for _, forced := range []string{`"enable_thinking":true`, `"reasoning":`, `"thinking":`, `"includeThoughts":true`} {
					if strings.Contains(string(body), forced) {
						t.Error("asking for previews changed the provider settings")
					}
				}
				writeEvents(w, tc.first...)
				select {
				case <-gate:
					writeEvents(w, tc.last...)
				case <-r.Context().Done():
				}
			}))
			defer upstream.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			req := roundRequest(tc.provider, upstream.URL)
			req.IncludeThinking = true
			req.Model.ModelConfigs = `{"enable_thinking":false}`
			stream, err := client.HarnessRoundStream(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			for i, want := range []string{"甲", "乙"} {
				frame, err := stream.Recv()
				if err != nil || frame.Done || frame.Turn != nil || frame.TextDelta != "" || frame.ThinkingDelta != want {
					t.Fatalf("expected independent preview %d: %v", i, err)
				}
				if i == 0 {
					close(gate)
				}
			}
			text, err := stream.Recv()
			if err != nil || text.Done || text.Turn != nil || text.TextDelta != "答" || text.ThinkingDelta != "" {
				t.Fatal("public text and previews were mixed", err)
			}
			final, err := stream.Recv()
			if err != nil || !final.Done || final.ThinkingDelta != "" || final.TextDelta != "" || final.GetTurn().GetText() != "答" {
				t.Fatal("wrong final turn", err)
			}
			if tc.provider == "openai-responses" && strings.Join(final.Turn.EncryptedReasoning, "") != "opaque" {
				t.Fatal("opaque continuation data was lost or polluted")
			}
			if _, err := stream.Recv(); err != io.EOF {
				t.Fatal("invalid terminal frame", err)
			}
		})
	}
	// A compatible server may ignore stream=true. Forward its actual summary
	// once, never split the answer into artificial deltas. Unary stays unchanged.
	for _, tc := range []struct{ provider, response string }{
		{"openai", `{"choices":[{"message":{"content":"answer","reasoning_content":"summary"},"finish_reason":"stop"}]}`},
		{"openai-responses", `{"status":"completed","output":[{"type":"reasoning","encrypted_content":"opaque","summary":[{"type":"reasoning_text","text":"hidden"},{"type":"summary_text","text":"summary"}]},{"type":"message","content":[{"type":"output_text","text":"answer"}]}]}`},
		{"anthropic", `{"type":"message","content":[{"type":"thinking","thinking":"summary","signature":"opaque"},{"type":"redacted_thinking","data":"hidden"},{"type":"text","text":"answer"}],"stop_reason":"end_turn"}`},
		{"gemini", `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"summary","thought":true,"thoughtSignature":"opaque"},{"text":"answer"}]}}]}`},
	} {
		t.Run("json-"+tc.provider, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, tc.response)
			}))
			defer server.Close()
			req := roundRequest(tc.provider, server.URL)
			req.IncludeThinking = true
			unary, err := client.HarnessRound(t.Context(), req)
			if err != nil || !unary.Done || unary.ThinkingDelta != "" || unary.GetTurn().GetText() != "answer" {
				t.Fatal("unexpected unary reply", err)
			}
			stream, err := client.HarnessRoundStream(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			preview, err := stream.Recv()
			if err != nil || preview.ThinkingDelta != "summary" || preview.Done || preview.Turn != nil || preview.TextDelta != "" {
				t.Fatal("missing or unsafe JSON preview", err)
			}
			final, err := stream.Recv()
			if err != nil || !final.Done || final.TextDelta != "" || final.ThinkingDelta != "" || final.GetTurn().GetText() != "answer" {
				t.Fatal("answer changed on JSON fallback", err)
			}
			if _, err := stream.Recv(); err != io.EOF {
				t.Fatal("unexpected extra JSON frame", err)
			}
		})
	}
	t.Run("preview-alone-is-not-a-turn", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeEvents(w, `{"choices":[{"delta":{"reasoning":"summary"},"finish_reason":"stop"}]}`)
		}))
		defer server.Close()
		req := roundRequest("openai", server.URL)
		req.IncludeThinking = true
		stream, err := client.HarnessRoundStream(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		preview, err := stream.Recv()
		if err != nil || preview.ThinkingDelta != "summary" || preview.Done || preview.Turn != nil || preview.TextDelta != "" {
			t.Fatal("missing summary preview", err)
		}
		if frame, err := stream.Recv(); err == nil || err == io.EOF || frame != nil {
			t.Fatal("preview counted as a successful turn")
		}
	})
	t.Run("preview-limit-does-not-truncate-tools", func(t *testing.T) {
		const limit = 128 << 10
		large := strings.Repeat("字", limit/3+1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeEvents(w,
				`{"choices":[{"delta":{"reasoning":"a"}}]}`,
				fmt.Sprintf(`{"choices":[{"delta":{"reasoning_content":"%s"}}]}`, large),
				`{"choices":[{"delta":{"reasoning":"overflow"}}]}`,
				`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"example_tool","arguments":"{\"private\":1}"}}]},"finish_reason":"tool_calls"}]}`)
		}))
		defer server.Close()
		req := roundRequest("openai", server.URL)
		req.IncludeThinking = true
		stream, err := client.HarnessRoundStream(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		first, err := stream.Recv()
		if err != nil || first.ThinkingDelta != "a" {
			t.Fatal("missing preview", err)
		}
		f, err := stream.Recv()
		if err != nil || !utf8.ValidString(f.ThinkingDelta) || f.ThinkingDelta != large[:(limit-1)/3*3] {
			t.Fatal("preview not truncated at rune boundary", err)
		}
		final, err := stream.Recv()
		if err != nil || !final.Done || final.ThinkingDelta != "" || final.GetTurn().GetText() != "" || len(final.GetTurn().GetCalls()) != 1 ||
			string(final.Turn.Calls[0].Arguments) != `{"private":1}` {
			t.Fatal("truncation invalidated tool calls", err)
		}
	})
}
