package inference_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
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

func sampleImages(t *testing.T) (*pb.ImageInput, *pb.ImageInput) {
	t.Helper()
	var a, b bytes.Buffer
	im := image.NewRGBA(image.Rect(0, 0, 2, 1))
	im.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := png.Encode(&a, im); err != nil {
		t.Fatal(err)
	}
	im.Set(0, 0, color.RGBA{B: 255, A: 255})
	if err := jpeg.Encode(&b, im.SubImage(image.Rect(0, 0, 1, 1)), nil); err != nil {
		t.Fatal(err)
	}
	return &pb.ImageInput{MimeType: "image/png", Data: a.Bytes(), Source: "turn", Ordinal: 1},
		&pb.ImageInput{MimeType: "image/jpeg", Data: b.Bytes(), Source: "turn", Ordinal: 2}
}

func checkImageRequest(t *testing.T, body []byte, q *pb.HarnessRoundRequest) {
	t.Helper()
	m := q.Model
	field, content := "messages", "content"
	switch m.Provider {
	case "openai-responses":
		field = "input"
	case "gemini":
		field, content = "contents", "parts"
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(body, &raw) != nil {
		t.Error("bad JSON")
		return
	}
	var messages []map[string]any
	if json.Unmarshal(raw[field], &messages) != nil || len(messages) == 0 || messages[0]["role"] != "user" {
		t.Error("missing user message")
		return
	}
	var expected []any
	text := func(s string) {
		block := map[string]any{"text": s}
		switch m.Provider {
		case "openai-responses":
			block["type"] = "input_text"
		case "openai", "anthropic":
			block["type"] = "text"
		}
		expected = append(expected, block)
	}
	if m.UserPrompt != "" {
		text(m.UserPrompt)
	}
	for _, img := range m.Images {
		if img.Source != "turn" {
			text(fmt.Sprintf("[历史第 %s 轮，第 %d 张图片]", strings.TrimPrefix(img.Source, "history:"), img.Ordinal))
		}
		data := base64.StdEncoding.EncodeToString(img.Data)
		dataURI := "data:" + img.MimeType + ";base64," + data
		var block map[string]any
		switch m.Provider {
		case "openai":
			block = map[string]any{"type": "image_url", "image_url": map[string]any{"url": dataURI}}
		case "openai-responses":
			block = map[string]any{"type": "input_image", "image_url": dataURI}
		case "anthropic":
			block = map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": img.MimeType, "data": data}}
		case "gemini":
			block = map[string]any{"inlineData": map[string]any{"mimeType": img.MimeType, "data": data}}
		}
		expected = append(expected, block)
		if bytes.Count(body, []byte(data)) != 1 {
			t.Error("image missing or duplicated")
		}
	}
	if !reflect.DeepEqual(messages[0][content], expected) {
		t.Error("incorrect user content, MIME, image bytes, order or history labels")
	}
	if len(q.History) > 0 {
		if len(messages) < 3 || !bytes.Contains(body, []byte("lookup_ok")) || !bytes.Contains(body, []byte("call_123")) {
			t.Error("lost tool history")
		}
		if m.Provider == "openai-responses" && !bytes.Contains(body, []byte("opaque_reason")) || m.Provider == "gemini" && !bytes.Contains(body, []byte("opaque_sig")) {
			t.Error("lost provider state")
		}
	}
}

func TestImageProtocols(t *testing.T) {
	client := inferenceClient(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	a, b := sampleImages(t)
	// A turn can contain documents before, after, or between its images.
	b.Ordinal = 5
	old := &pb.ImageInput{MimeType: b.MimeType, Data: b.Data, Source: "history:7", Ordinal: 20}
	for _, tc := range []struct {
		provider, answer string
		events           []string
	}{
		{"openai", `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`,
			[]string{`{"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`, "[DONE]"}},
		{"openai-responses", `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]}`,
			[]string{`{"type":"response.output_text.delta","delta":"ok"}`, `{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]}}`}},
		{"anthropic", `{"type":"message","stop_reason":"end_turn","content":[{"type":"text","text":"ok"}]}`,
			[]string{`{"type":"message_start"}`, `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`, `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`, `{"type":"content_block_stop","index":0}`, `{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`, `{"type":"message_stop"}`}},
		{"gemini", `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"ok"}]}}]}`,
			[]string{`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"ok"}]}}]}`}},
	} {
		for _, mode := range []string{"chat", "chat-stream", "agent", "agent-image-only", "agent-history-only", "agent-stream"} {
			t.Run(tc.provider+"/"+mode, func(t *testing.T) {
				q := roundRequest(tc.provider, "")
				q.Model.SystemPrompt = ""
				q.Model.ModelConfigs = `{"supports_vision":true}`
				q.Model.Images = []*pb.ImageInput{a, b}
				switch mode {
				case "chat":
					q.Model.UserPrompt = ""
					q.Model.Images = []*pb.ImageInput{a}
				case "agent":
					q.Model.Images = []*pb.ImageInput{b, a}
				case "agent-image-only":
					q.Model.UserPrompt = ""
					q.Model.Images = []*pb.ImageInput{b}
				case "agent-history-only", "agent-stream":
					q.Model.Images = []*pb.ImageInput{a, old}
					if mode == "agent-history-only" {
						q.Model.Images = []*pb.ImageInput{old}
					}
					q.History = []*pb.HarnessTurn{{Calls: []*pb.HarnessCall{{Id: "call_123", Name: "view_image", Arguments: []byte("{}"), Signature: "opaque_sig"}}, Results: []string{"lookup_ok"}, EncryptedReasoning: []string{"opaque_reason"}}}
				}
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					body, err := io.ReadAll(r.Body)
					if err != nil {
						t.Error(err)
					}
					checkImageRequest(t, body, q)
					if mode == "agent-history-only" && bytes.Contains(body, []byte(base64.StdEncoding.EncodeToString(a.Data))) {
						t.Error("unselected image was resent with requested historical image")
					}
					if strings.HasSuffix(mode, "-stream") {
						w.Header().Set("Content-Type", "text/event-stream")
						writeEvents(w, tc.events...)
					} else {
						io.WriteString(w, tc.answer)
					}
				}))
				defer srv.Close()
				q.Model.Host = srv.URL
				var answer string
				switch mode {
				case "chat":
					resp, err := client.ChatGenerateWorkerV2(ctx, q.Model)
					if err != nil || !resp.GetDone() {
						t.Fatalf("chat: %v", err)
					}
					answer = resp.Answer
				case "chat-stream":
					s, err := client.ChatGenerateStreamWorkerV2(ctx, q.Model)
					if err != nil {
						t.Fatal(err)
					}
					for {
						frame, err := s.Recv()
						if err == io.EOF {
							break
						}
						if err != nil {
							t.Fatal(err)
						}
						if frame.Done {
							answer = frame.Answer
						}
					}
				case "agent", "agent-image-only", "agent-history-only":
					resp, err := client.HarnessRoundV2(ctx, q)
					if err != nil || !resp.GetDone() {
						t.Fatalf("agent: %v", err)
					}
					answer = resp.GetTurn().GetText()
				case "agent-stream":
					s, err := client.HarnessRoundStreamV2(ctx, q)
					if err != nil {
						t.Fatal(err)
					}
					for {
						frame, err := s.Recv()
						if err == io.EOF {
							break
						}
						if err != nil {
							t.Fatal(err)
						}
						if frame.Done {
							answer = frame.GetTurn().GetText()
						}
					}
				}
				if answer != "ok" {
					t.Fatal("missing final answer")
				}
			})
		}
	}
}

func TestImageRequestValidation(t *testing.T) {
	client := inferenceClient(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "private-image-echo", 400)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	a, _ := sampleImages(t)
	m := roundRequest("openai", srv.URL).Model
	m.ModelConfigs = `{"supports_vision":true}`
	for _, images := range [][]*pb.ImageInput{
		nil, {a, a, a, a, a},
		{{MimeType: "image/gif", Data: a.Data, Source: "turn", Ordinal: 1}},
		{{MimeType: "image/jpeg", Data: a.Data, Source: "turn", Ordinal: 1}},
		{{MimeType: a.MimeType, Data: a.Data, Source: "history:https://private.invalid", Ordinal: 1}},
		{{MimeType: a.MimeType, Data: a.Data, Source: "turn"}},
		{{MimeType: a.MimeType, Data: a.Data, Source: "turn", Ordinal: 21}},
	} {
		m.Images = images
		if _, err := client.ChatGenerateWorkerV2(ctx, m); status.Code(err) != codes.InvalidArgument {
			t.Errorf("invalid input was not rejected: %v", err)
		}
	}
	m.Images = []*pb.ImageInput{a}
	if _, err := client.ChatGenerateWorker(ctx, m); status.Code(err) != codes.InvalidArgument || calls.Load() != 0 {
		t.Fatal("invalid images or legacy method reached the provider")
	}
	for _, cfg := range []string{"", `{"supports_vision":false}`, `{"SUPPORTS_VISION":true}`} {
		m.ModelConfigs = cfg
		if _, err := client.ChatGenerateWorkerV2(ctx, m); status.Code(err) != codes.FailedPrecondition || calls.Load() != 0 {
			t.Fatalf("missing capability was not rejected: %v", err)
		}
	}
	m.ModelConfigs = `{"supports_vision":true}`
	if _, err := client.ChatGenerateWorkerV2(ctx, m); status.Code(err) != codes.InvalidArgument || strings.Contains(err.Error(), "private-image-echo") || calls.Load() != 1 {
		t.Fatal("upstream error leaked or was retried")
	}
}

// A protobuf below 20 MiB can exceed the endpoint's limit after
// JSON escaping and base64 encoding. Reject the entire body before sending.
func TestImageEncodedBodyLimit(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "unexpected call", 500)
	}))
	defer srv.Close()
	a, _ := sampleImages(t)
	raw := roundRequest("gemini", srv.URL)
	raw.Model.UserPrompt = strings.Repeat("<", 3_400_000)
	raw.Model.Images = []*pb.ImageInput{a}
	raw.Model.ModelConfigs = `{"supports_vision":true}`
	if _, err := inferenceClient(t).HarnessRoundV2(ctx, raw); status.Code(err) != codes.ResourceExhausted || calls.Load() != 0 {
		t.Fatalf("over-budget encoded request not blocked: %v", err)
	}
}
