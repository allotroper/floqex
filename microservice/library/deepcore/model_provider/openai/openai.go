package openai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/microservice/library/logger"

	"github.com/sashabaranov/go-openai"
)

type Provider struct {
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
		Transport: &closeConnTransport{RoundTripper: http.DefaultTransport},
	}
	return cfg, nil
}

type chatRequestFactory struct {
	input base.ChatGenerateInput
}

func newChatRequestFactory(input base.ChatGenerateInput) *chatRequestFactory {
	return &chatRequestFactory{input: input}
}

func (f *chatRequestFactory) buildClientConfig() (openai.ClientConfig, error) {
	if strings.TrimSpace(f.input.SecretKey) == "" {
		return openai.ClientConfig{}, errors.New("secretKey is required")
	}

	cfg := openai.DefaultConfig(f.input.SecretKey)
	if host := strings.TrimSpace(f.input.Host); host != "" {
		cfg.BaseURL = strings.TrimRight(host, "/")
	}
	return cfg, nil
}

func (f *chatRequestFactory) buildMessages() ([]openai.ChatCompletionMessage, error) {
	messages := make([]openai.ChatCompletionMessage, 0, 2)
	if systemPrompt := strings.TrimSpace(f.input.SystemPrompt); systemPrompt != "" {
		logger.DebugString("Inference", "OpenAI.ChatGenerate.SystemPrompt", systemPrompt)
		messages = append(messages, openai.ChatCompletionMessage{
			Role:    openai.ChatMessageRoleSystem,
			Content: systemPrompt,
		})
	}

	userContent := strings.TrimSpace(f.input.UserPrompt)
	if userContent == "" {
		userContent = strings.TrimSpace(f.input.Prompt)
	}
	if userContent == "" {
		return nil, errors.New("userPrompt or prompt is required")
	}
	logger.DebugString("Inference", "OpenAI.ChatGenerate.UserPrompt", userContent)
	messages = append(messages, openai.ChatCompletionMessage{
		Role:    openai.ChatMessageRoleUser,
		Content: userContent,
	})
	return messages, nil
}

func (f *chatRequestFactory) applyModelConfigs(req *openai.ChatCompletionRequest) error {
	if strings.TrimSpace(f.input.ModelConfigs) == "" || f.input.ModelConfigs == "null" {
		return nil
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(f.input.ModelConfigs), &raw); err != nil {
		return err
	}
	normalizeThinkingCompat(raw)
	data, _ := json.Marshal(raw)
	if err := json.Unmarshal(data, req); err != nil {
		return err
	}
	return nil
}

func (f *chatRequestFactory) applyRuntimeOverrides(req *openai.ChatCompletionRequest, messages []openai.ChatCompletionMessage) error {
	model := strings.TrimSpace(f.input.Model)
	if model == "" {
		return errors.New("model is required")
	}

	req.Model = model
	req.Messages = messages
	return nil
}

func normalizeThinkingCompat(raw map[string]any) map[string]any {
	if raw == nil {
		return nil
	}
	enable, exists := readEnableThinking(raw)
	if !exists {
		return nil
	}

	extras := make(map[string]any)
	ctk, _ := raw["chat_template_kwargs"].(map[string]any)
	if ctk == nil {
		ctk = make(map[string]any)
	}
	ctk["enable_thinking"] = enable
	raw["chat_template_kwargs"] = ctk
	raw["enable_thinking"] = enable
	extras["chat_template_kwargs"] = ctk
	extras["enable_thinking"] = enable

	return extras
}

func readEnableThinking(raw map[string]any) (bool, bool) {
	if v, ok := raw["enable_thinking"]; ok {
		if b, ok2 := v.(bool); ok2 {
			return b, true
		}
	}
	if ctk, ok := raw["chat_template_kwargs"].(map[string]any); ok {
		if v, ok2 := ctk["enable_thinking"]; ok2 {
			if b, ok3 := v.(bool); ok3 {
				return b, true
			}
		}
	}
	return false, false
}

func (f *chatRequestFactory) Build() (openai.ClientConfig, openai.ChatCompletionRequest, error) {
	cfg, err := f.buildClientConfig()
	if err != nil {
		return openai.ClientConfig{}, openai.ChatCompletionRequest{}, err
	}
	messages, err := f.buildMessages()
	if err != nil {
		return openai.ClientConfig{}, openai.ChatCompletionRequest{}, err
	}

	req := openai.ChatCompletionRequest{}
	if err := f.applyModelConfigs(&req); err != nil {
		return openai.ClientConfig{}, openai.ChatCompletionRequest{}, err
	}
	if err := f.applyRuntimeOverrides(&req, messages); err != nil {
		return openai.ClientConfig{}, openai.ChatCompletionRequest{}, err
	}
	return cfg, req, nil
}

func (p *Provider) buildChatConfig(input base.ChatGenerateInput) (openai.ClientConfig, openai.ChatCompletionRequest, error) {
	return newChatRequestFactory(input).Build()
}

func (p *Provider) TextEmbedding(text string) ([]float32, error) {
	cfg, err := embeddingClientConfig(p)
	if err != nil {
		return nil, err
	}

	client := openai.NewClientWithConfig(cfg)
	resp, err := client.CreateEmbeddings(
		context.Background(),
		openai.EmbeddingRequest{
			Input: []string{text},
			Model: openai.EmbeddingModel(p.Model),
		},
	)
	if err != nil {
		logger.ErrorString("Embedding", "EmbedText", err.Error())
		return nil, err
	}

	return resp.Data[0].Embedding, nil
}

func (p *Provider) ChatGenerate(ctx context.Context, input base.ChatGenerateInput) (string, string, error) {
	cfg, req, err := p.buildChatConfig(input)
	if err != nil {
		return "", "", err
	}
	payload, useRaw := buildRequestPayload(&req, input, false)
	if useRaw {
		return chatGenerateRaw(ctx, cfg, input.SecretKey, payload)
	}

	client := openai.NewClientWithConfig(cfg)
	resp, err := client.CreateChatCompletion(ctx, req)
	if err != nil {
		logger.ErrorString("Inference", "OpenAI.ChatGenerate", err.Error())
		return "", "", err
	}
	if len(resp.Choices) == 0 {
		return "", "", nil
	}
	answer := resp.Choices[0].Message.Content
	thinking := resp.Choices[0].Message.ReasoningContent
	return answer, thinking, nil
}

func (p *Provider) ChatGenerateStream(ctx context.Context, input base.ChatGenerateInput, onAppend func(text string) error, onThinkAppend func(text string) error) (string, string, error) {
	cfg, req, err := p.buildChatConfig(input)
	if err != nil {
		return "", "", err
	}
	req.Stream = true
	payload, useRaw := buildRequestPayload(&req, input, true)
	if useRaw {
		return chatGenerateStreamRaw(ctx, cfg, input.SecretKey, payload, onAppend, onThinkAppend)
	}

	client := openai.NewClientWithConfig(cfg)
	stream, err := client.CreateChatCompletionStream(ctx, req)
	if err != nil {
		logger.ErrorString("Inference", "OpenAI.ChatGenerateStream", err.Error())
		return "", "", err
	}
	defer stream.Close()

	var full strings.Builder
	var thinkFull strings.Builder
	for {
		chunk, recvErr := stream.Recv()
		if errors.Is(recvErr, io.EOF) {
			return full.String(), thinkFull.String(), nil
		}
		if recvErr != nil {
			logger.ErrorString("Inference", "OpenAI.ChatGenerateStream.Recv", recvErr.Error())
			return "", "", recvErr
		}
		appendText := ""
		if len(chunk.Choices) > 0 {
			appendText = chunk.Choices[0].Delta.Content
		}
		thinkAppendText := ""
		if len(chunk.Choices) > 0 {
			thinkAppendText = chunk.Choices[0].Delta.ReasoningContent
		}
		if thinkAppendText != "" {
			thinkFull.WriteString(thinkAppendText)
			if onThinkAppend != nil {
				if err = onThinkAppend(thinkAppendText); err != nil {
					return "", "", err
				}
			}
		}
		if appendText == "" {
			continue
		}
		full.WriteString(appendText)
		if onAppend != nil {
			if err = onAppend(appendText); err != nil {
				return "", "", err
			}
		}
	}
}
