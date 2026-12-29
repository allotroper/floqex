package inference_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	pb "github.com/allotroper/floqex/microservice/app/rpc/pb/server/inference"
	"github.com/allotroper/floqex/microservice/app/rpc/services/inference"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/base"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func inferenceClient(t *testing.T) pb.InferenceServiceClient {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer(grpc.WaitForHandlers(true))
	pb.RegisterInferenceServiceServer(server, &inference.Service{})
	stopped := make(chan struct{})
	go func() { defer close(stopped); _ = server.Serve(listener) }()
	t.Cleanup(func() { server.Stop(); listener.Close(); <-stopped })
	conn, err := grpc.NewClient("passthrough:///inference", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return pb.NewInferenceServiceClient(conn)
}

// Exercise both actual RPC methods, including the final Done frame and the
// compatibility fallback from user_prompt to prompt.
func TestChatProtocols(t *testing.T) {
	client := inferenceClient(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	for _, tc := range []struct {
		provider, path, streamPath, header, key, body, response, events string
	}{
		{
			"openai", "/chat/completions", "", "Authorization", "Bearer fixture",
			`{"model":"example","messages":[{"role":"system","content":"rules"},{"role":"user","content":"question"}],"temperature":0,"top_p":0.8,"max_tokens":2048,"enable_thinking":true,"chat_template_kwargs":{"enable_thinking":true}}`,
			`{"choices":[{"message":{"reasoning_content":"idea","content":"hello"},"finish_reason":"stop"}]}`,
			`data: {"choices":[{"delta":{"reasoning_content":"idea"}}]}

data: {"choices":[{"delta":{"content":"he"}}]}

data: {"choices":[{"delta":{"content":"llo"}}]}

data: [DONE]

`,
		},
		{
			"openai-responses", "/responses", "", "Authorization", "Bearer fixture",
			`{"model":"example","instructions":"rules","input":"question","max_output_tokens":2048,"store":false,"reasoning":{"effort":"medium","summary":"auto"}}`,
			`{"status":"completed","output":[{"type":"reasoning","summary":[{"type":"summary_text","text":"idea"}]},{"type":"message","content":[{"type":"output_text","text":"he"},{"type":"output_text","text":"llo"}]}]}`,
			`event: response.created
data: {"type":"response.created"}

data: {"type":"response.reasoning_summary_text.delta","delta":"idea"}

event: response.output_text.delta
data: {"type":"response.output_text.delta",
data: "delta":"he"}

data: {"type":"response.output_text.delta","delta":"llo"}

data: {"type":"response.output_text.done","text":"hello"}

data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"hello"}]}]}}

`,
		},
		{
			"anthropic", "/messages", "", "X-Api-Key", "fixture",
			`{"model":"example","system":"rules","messages":[{"role":"user","content":"question"}],"max_tokens":2048,"thinking":{"type":"enabled","budget_tokens":1024}}`,
			`{"type":"message","content":[{"type":"thinking","thinking":"idea"},{"type":"text","text":"he"},{"type":"text","text":"llo"}],"stop_reason":"end_turn"}`,
			`event: message_start
data: {"type":"message_start"}

event: ping
data: {"type":"ping"}

data: {"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"idea"}}

data: {"type":"content_block_delta","delta":{"type":"signature_delta","signature":"ignore"}}

data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"he"}}

data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"llo"}}

data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}

event: message_stop
data: {"type":"message_stop"}

`,
		},
		{
			"gemini", "/models/example:generateContent", "/models/example:streamGenerateContent?alt=sse", "X-Goog-Api-Key", "fixture",
			`{"systemInstruction":{"parts":[{"text":"rules"}]},"contents":[{"role":"user","parts":[{"text":"question"}]}],"generationConfig":{"temperature":0,"topP":0.8,"maxOutputTokens":2048,"thinkingConfig":{"includeThoughts":true}}}`,
			`{"candidates":[{"content":{"parts":[{"thought":true,"text":"idea"},{"text":"he"},{"text":"llo"}]},"finishReason":"STOP"}]}`,
			`data: {"candidates":[{"content":{"parts":[{"thought":true,"text":"idea"},{"text":"he"}]}}]}

data: {"candidates":[{"content":{"parts":[{"text":"llo"}]},"finishReason":"STOP"}]}

`,
		},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			for _, stream := range []bool{false, true} {
				path := tc.path
				if stream && tc.streamPath != "" {
					path = tc.streamPath
				}
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodPost || r.URL.RequestURI() != "/gateway/v1"+path || r.Header.Get("Content-Type") != "application/json" {
						t.Error("wrong route or content type")
					}
					for _, name := range []string{"Authorization", "X-Api-Key", "X-Goog-Api-Key"} {
						want := ""
						if name == tc.header {
							want = tc.key
						}
						if r.Header.Get(name) != want {
							t.Errorf("unexpected %s header", name)
						}
					}
					if tc.provider == "anthropic" && r.Header.Get("Anthropic-Version") != "2023-06-01" {
						t.Error("missing Anthropic version")
					}
					var got, want map[string]any
					if json.NewDecoder(r.Body).Decode(&got) != nil || json.Unmarshal([]byte(tc.body), &want) != nil {
						t.Error("invalid body")
						return
					}
					if stream && tc.provider != "gemini" {
						want["stream"] = true
					}
					if !reflect.DeepEqual(got, want) {
						t.Errorf("unexpected fields for %s stream=%v: got %v, want %v", tc.provider, stream, got, want)
					}
					if stream {
						w.Header().Set("Content-Type", "text/event-stream")
						fmt.Fprint(w, strings.ReplaceAll(": heartbeat\n\n"+tc.events, "\n", "\r\n"))
					} else {
						w.Header().Set("Content-Type", "application/json")
						fmt.Fprint(w, tc.response)
					}
				}))
				defer server.Close()
				req := &pb.ChatGenerateWorkerRequest{Provider: tc.provider, Host: server.URL + "/gateway/v1/", SecretKey: "fixture", Model: "example", SystemPrompt: "rules", Prompt: "question", ModelConfigs: `{"model_name":"ignored","model_type":"llm","model":"wrong","stream":true,"secret_key":"must-not-be-sent","max_tokens":2048,"temperature":0,"top_p":0.8,"enable_thinking":true}`}
				if tc.provider == "gemini" {
					req.Model = "models/example"
				}
				if !stream {
					res, err := client.ChatGenerateWorker(ctx, req)
					if err != nil || !res.GetDone() || res.GetAnswer() != "hello" || res.GetThink() != "idea" {
						t.Fatalf("unexpected unary result: %v %v", res, err)
					}
					continue
				}
				s, err := client.ChatGenerateStreamWorker(ctx, req)
				if err != nil {
					t.Fatal(err)
				}
				var deltas []string
				for {
					ev, err := s.Recv()
					if err == io.EOF {
						break
					}
					if err != nil {
						t.Fatal(err)
					}
					switch {
					case ev.Done:
						deltas = append(deltas, "done/"+ev.Answer+"/"+ev.Think)
					case ev.ThinkAppend != "":
						deltas = append(deltas, "think/"+ev.ThinkAppend)
					default:
						deltas = append(deltas, "text/"+ev.Append)
					}
				}
				if !reflect.DeepEqual(deltas, []string{"think/idea", "text/he", "text/llo", "done/hello/idea"}) {
					t.Errorf("deltas: %v", deltas)
				}
			}
		})
	}
}

func TestChatStreamFailures(t *testing.T) {
	for _, tc := range []struct{ provider, body string }{
		{"openai", "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n"},
		{"openai", "data: bad-json\n\ndata: [DONE]\n\n"},
		{"openai", "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"},\"finish_reason\":\"length\"}]}\n\ndata: [DONE]\n\n"},
		{"openai-responses", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\ndata: {\"type\":\"response.incomplete\"}\n\n"},
		{"openai-responses", "data: {\"type\":\"response.failed\"}\n\n"},
		{"anthropic", "event: error\ndata: {\"type\":\"error\",\"error\":{\"message\":\"private\"}}\n\n"},
		{"anthropic", "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"partial\"}}\n\n"},
		{"gemini", "data: {\"candidates\":[{\"finishReason\":\"SAFETY\",\"content\":{\"parts\":[{\"text\":\"partial\"}]}}]}\n\n"},
		{"gemini", "data: {\"promptFeedback\":{\"blockReason\":\"SAFETY\"}}\n\n"},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, tc.body) }))
			defer server.Close()
			provider, err := model_provider.MakeChatProvider(tc.provider)
			if err != nil {
				t.Fatal(err)
			}
			answer, thought, err := provider.ChatGenerateStream(t.Context(), base.ChatGenerateInput{Host: server.URL, SecretKey: "fixture", Model: "demo", UserPrompt: "hi", ModelConfigs: `{"enable_thinking":false}`}, nil, nil)
			if err == nil || answer != "" || thought != "" || strings.Contains(err.Error(), "private") {
				t.Errorf("unexpected success or leaked data: %v", err)
			}
		})
	}
}

func TestChatOutputLimitStatus(t *testing.T) {
	client := inferenceClient(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Stream bool `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !request.Stream {
			fmt.Fprint(w, `{"choices":[{"message":{"content":"partial"},"finish_reason":"length"}]}`)
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
		if strings.Contains(r.URL.Path, "/limit/") {
			fmt.Fprint(w, "data: {\"choices\":[{\"finish_reason\":\"length\"}]}\n\ndata: [DONE]\n\n")
		}
	}))
	defer server.Close()

	req := &pb.ChatGenerateWorkerRequest{Provider: "openai", Host: server.URL + "/limit", SecretKey: "fixture", Model: "test", UserPrompt: "hello"}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	checkLimit := func(err error) {
		t.Helper()
		result := status.Convert(err)
		if result.Code() != codes.ResourceExhausted || result.Message() != "model_output_limit_reached" {
			t.Fatalf("unexpected output limit status: %v", err)
		}
	}
	resp, err := client.ChatGenerateWorker(ctx, req)
	if resp.GetDone() {
		t.Fatal("output limit returned a completed answer")
	}
	checkLimit(err)
	for _, hitLimit := range []bool{true, false} {
		if !hitLimit {
			req.Host = server.URL
		}
		stream, err := client.ChatGenerateStreamWorker(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		event, err := stream.Recv()
		if err != nil || event.GetDone() || event.GetAppend() != "partial" {
			t.Fatalf("unexpected partial response: %v, %v", event, err)
		}
		event, err = stream.Recv()
		if event.GetDone() {
			t.Fatal("incomplete stream returned a completed answer")
		}
		if hitLimit {
			checkLimit(err)
		} else if err == nil || err == io.EOF || status.Code(err) == codes.ResourceExhausted ||
			status.Convert(err).Message() == "model_output_limit_reached" {
			t.Fatalf("interrupted stream misclassified: %v", err)
		}
	}
}

func TestChatCancellation(t *testing.T) {
	provider, err := model_provider.MakeChatProvider("openai-responses")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hi\"}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	for _, cancelInCallback := range []bool{true, false} {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		stop := errors.New("callback stopped")
		_, _, err := provider.ChatGenerateStream(ctx, base.ChatGenerateInput{Host: server.URL, SecretKey: "fixture", Model: "demo", UserPrompt: "hi"}, func(string) error {
			if cancelInCallback {
				cancel()
				return nil
			}
			return stop
		}, nil)
		cancel()
		if cancelInCallback && !errors.Is(err, context.Canceled) || !cancelInCallback && !errors.Is(err, stop) {
			t.Errorf("unexpected stream error: %v", err)
		}
	}
}

func TestChatProviderErrors(t *testing.T) {
	client := inferenceClient(t)
	for _, tc := range []struct {
		httpStatus int
		want       codes.Code
	}{
		{401, codes.PermissionDenied}, {403, codes.PermissionDenied}, {404, codes.NotFound},
		{400, codes.InvalidArgument}, {422, codes.InvalidArgument}, {429, codes.ResourceExhausted},
		{503, codes.Unavailable}, {307, codes.Unavailable},
	} {
		t.Run(http.StatusText(tc.httpStatus), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/messages" {
					t.Error("unexpected redirect")
				}
				w.Header().Set("Location", "/unexpected")
				w.WriteHeader(tc.httpStatus)
				fmt.Fprint(w, `{"error":{"message":"private-prompt fixture-key"}}`)
			}))
			defer server.Close()
			req := &pb.ChatGenerateWorkerRequest{Provider: "anthropic", Host: server.URL, SecretKey: "fixture-key", Model: "test", UserPrompt: "private-prompt"}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			res, err := client.ChatGenerateWorker(ctx, req)
			if res.GetDone() || status.Code(err) != tc.want || strings.Contains(err.Error(), "fixture-key") || strings.Contains(err.Error(), "private-prompt") {
				t.Errorf("unexpected or unsafe provider error (code %v)", status.Code(err))
			}
		})
	}
}

func TestChatOptions(t *testing.T) {
	for _, tc := range []struct{ provider, model, settings, body, reply string }{
		{"openai", "gpt-4o", `{"temperature":0,"max_tokens":100,"enable_thinking":false}`,
			`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"temperature":0,"max_completion_tokens":100}`, `{"choices":[{"message":{"content":"OK"}}]}`},
		{"openai", "custom", `{"temperature":0,"top_p":0,"chat_template_kwargs":{"enable_thinking":false}}`,
			`{"model":"custom","messages":[{"role":"user","content":"hi"}],"temperature":0,"top_p":0,"chat_template_kwargs":{"enable_thinking":false},"enable_thinking":false}`, `{"choices":[{"message":{"content":"OK"}}]}`},
		{"openai-responses", "test", `{"temperature":0,"top_p":0,"enable_thinking":false}`,
			`{"model":"test","input":"hi","temperature":0,"top_p":0,"store":false}`, `{"output":[{"type":"message","content":[{"type":"output_text","text":"OK"}]}]}`},
		{"anthropic", "claude-sonnet-4-5", `{"temperature":0,"top_p":1,"enable_thinking":false}`,
			`{"model":"claude-sonnet-4-5","messages":[{"role":"user","content":"hi"}],"temperature":0,"max_tokens":4096}`, `{"content":[{"type":"text","text":"OK"}]}`},
		{"anthropic", "claude-sonnet-4-6", `{"enable_thinking":true,"max_tokens":3000}`,
			`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"hi"}],"thinking":{"type":"adaptive"},"max_tokens":3000}`, `{"content":[{"type":"text","text":"OK"}]}`},
		{"gemini", "test", "null", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`, `{"candidates":[{"content":{"parts":[{"text":"OK"}]}}]}`},
	} {
		t.Run(tc.provider+"-"+tc.model, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var got, want map[string]any
				if json.NewDecoder(r.Body).Decode(&got) != nil || json.Unmarshal([]byte(tc.body), &want) != nil || !reflect.DeepEqual(got, want) {
					t.Errorf("unexpected request: %v", got)
				}
				fmt.Fprint(w, tc.reply)
			}))
			defer server.Close()
			p, err := model_provider.MakeChatProvider(tc.provider)
			if err != nil {
				t.Fatal(err)
			}
			answer, think, err := p.ChatGenerate(t.Context(), base.ChatGenerateInput{Host: server.URL, SecretKey: "fixture", Model: tc.model, ModelConfigs: tc.settings, UserPrompt: "hi", Prompt: "unused"})
			if err != nil || answer != "OK" || think != "" {
				t.Errorf("unexpected result: %v", err)
			}
		})
	}
}

func TestInvalidChatInput(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("invalid request reached upstream") }))
	defer server.Close()
	if _, err := model_provider.MakeChatProvider("unsupported"); err == nil {
		t.Fatal("unknown protocol accepted")
	}
	for _, tc := range []struct{ provider, model, host, config string }{
		{"gemini", "models/../name", server.URL, ""},
		{"gemini", "models/name?key=other", server.URL, ""},
		{"openai", "test", server.URL + "?key=fixture", ""},
		{"anthropic", "test", server.URL, `{"max_tokens":512,"enable_thinking":true}`},
		{"openai-responses", "test", server.URL, `{"top_p":2}`},
		{"gemini", "test", server.URL, `[]`},
	} {
		p, err := model_provider.MakeChatProvider(tc.provider)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = p.ChatGenerate(t.Context(), base.ChatGenerateInput{Host: tc.host, SecretKey: "fixture", Model: tc.model, ModelConfigs: tc.config, UserPrompt: "hi"})
		if err == nil || strings.Contains(err.Error(), "fixture") {
			t.Error("invalid input accepted or disclosed")
		}
	}
}
