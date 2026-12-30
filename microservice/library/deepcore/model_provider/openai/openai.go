package openai

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/chat"
	"github.com/sashabaranov/go-openai"
)

type Provider struct {
	chat.Completions
	Model     string
	Host      string
	SecretKey string
}

type closeConnTransport struct {
	http.RoundTripper
}

func (t *closeConnTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req.Header.Set("Connection", "close")
	return t.RoundTripper.RoundTrip(req)
}

func embeddingClientConfig(p *Provider) (openai.ClientConfig, error) {
	secretKey := strings.TrimSpace(p.SecretKey)
	if secretKey == "" {
		return openai.ClientConfig{}, errors.New("provider secret key is required for embedding")
	}

	cfg := openai.DefaultConfig(secretKey)
	host := strings.TrimSpace(p.Host)
	if host == "" {
		return openai.ClientConfig{}, errors.New("provider host is required for embedding")
	}
	cfg.BaseURL = strings.TrimRight(host, "/")
	cfg.HTTPClient = &http.Client{
		Transport:     &closeConnTransport{RoundTripper: http.DefaultTransport},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       2 * time.Minute,
	}
	return cfg, nil
}

func (p *Provider) TextEmbedding(text string) ([]float32, error) {
	return p.TextEmbeddingContext(context.Background(), text)
}

func (p *Provider) TextEmbeddingContext(ctx context.Context, text string) ([]float32, error) {
	cfg, err := embeddingClientConfig(p)
	if err != nil {
		return nil, err
	}

	client := openai.NewClientWithConfig(cfg)
	resp, err := client.CreateEmbeddings(
		ctx,
		openai.EmbeddingRequest{
			Input: []string{text},
			Model: openai.EmbeddingModel(p.Model),
		},
	)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("embedding request failed")
	}

	if len(resp.Data) == 0 || len(resp.Data[0].Embedding) == 0 {
		return nil, errors.New("embedding provider returned an empty vector")
	}
	return resp.Data[0].Embedding, nil
}
