package chat_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/chat"
)

// A slow provider, driven by the virtual clock in TestHarnessRoundTimeout.
type slowProvider struct{}

func (slowProvider) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	if r.URL.Host == "redirect.invalid" {
		return &http.Response{StatusCode: http.StatusTemporaryRedirect, Body: http.NoBody,
			Header: http.Header{"Location": {"https://other.invalid/"}}}, nil
	}
	select {
	case <-r.Context().Done():
		return nil, r.Context().Err()
	case <-time.After(11 * time.Minute):
	}
	body := `{"choices":[{"message":{"content":"done"},"finish_reason":"stop"}]}`
	if r.Header.Get("Accept") == "text/event-stream" {
		body = `data: {"choices":[{"delta":{"content":"done"},"finish_reason":"stop"}]}` + "\n\n"
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestHarnessRoundTimeout(t *testing.T) {
	previous := http.DefaultTransport
	http.DefaultTransport = slowProvider{}
	defer func() { http.DefaultTransport = previous }()
	synctest.Test(t, func(t *testing.T) {
		input := base.ChatGenerateInput{Host: "https://slow.invalid", SecretKey: "fixture", Model: "demo", UserPrompt: "hi"}
		turn, err := chat.GenerateRound(t.Context(), "openai", input, nil, nil)
		if err != nil || turn.Text != "done" {
			t.Errorf("long unary round: %v, %v", turn, err)
		}
		var text string
		emit := func(delta string) error { text += delta; return nil }
		turn, err = chat.GenerateRoundStream(t.Context(), "openai", input, nil, nil, emit)
		if err != nil || turn.Text != "done" || text != turn.Text {
			t.Errorf("long streaming round: %v, %v", turn, err)
		}
		start := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		if _, err = chat.GenerateRoundStream(ctx, "openai", input, nil, nil, emit); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != time.Minute {
			t.Errorf("caller deadline ignored: %v", err)
		}
		provider, err := chat.New("openai")
		if err != nil {
			t.Fatal(err)
		}
		start = time.Now()
		if _, _, err = provider.ChatGenerate(t.Context(), input); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 10*time.Minute {
			t.Errorf("ordinary generation timeout changed: %v", err)
		}
		input.Host = "https://redirect.invalid"
		if _, err = chat.GenerateRound(t.Context(), "openai", input, nil, nil); !errors.Is(err, chat.HTTPError(http.StatusTemporaryRedirect)) {
			t.Errorf("provider redirect followed: %v", err)
		}
	})
}
