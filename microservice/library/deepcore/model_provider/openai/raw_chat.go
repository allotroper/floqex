package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/allotroper/floqex/microservice/library/logger"
	"github.com/sashabaranov/go-openai"
)

func postChatCompletionRaw(ctx context.Context, cfg openai.ClientConfig, apiKey string, payload any) (*http.Response, error) {
	endpoint := strings.TrimRight(cfg.BaseURL, "/") + "/chat/completions"
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewBuffer(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)
	client := &http.Client{
		Transport: &closeConnTransport{RoundTripper: http.DefaultTransport},
	}
	return client.Do(req)
}

func chatGenerateRaw(ctx context.Context, cfg openai.ClientConfig, apiKey string, payload any) (string, string, error) {
	resp, err := postChatCompletionRaw(ctx, cfg, apiKey, payload)
	if err != nil {
		logger.ErrorString("Inference", "OpenAI.ChatGenerate", err.Error())
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		err = fmt.Errorf("chat completion request failed: status=%d body=%s", resp.StatusCode, string(body))
		logger.ErrorString("Inference", "OpenAI.ChatGenerate", err.Error())
		return "", "", err
	}
	var rawResp openai.ChatCompletionResponse
	if err = json.NewDecoder(resp.Body).Decode(&rawResp); err != nil {
		logger.ErrorString("Inference", "OpenAI.ChatGenerate", err.Error())
		return "", "", err
	}
	if len(rawResp.Choices) == 0 {
		return "", "", nil
	}
	return rawResp.Choices[0].Message.Content, rawResp.Choices[0].Message.ReasoningContent, nil
}

func chatGenerateStreamRaw(ctx context.Context, cfg openai.ClientConfig, apiKey string, payload any, onAppend func(text string) error, onThinkAppend func(text string) error) (string, string, error) {
	resp, err := postChatCompletionRaw(ctx, cfg, apiKey, payload)
	if err != nil {
		logger.ErrorString("Inference", "OpenAI.ChatGenerateStream", err.Error())
		return "", "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		err = fmt.Errorf("chat completion stream request failed: status=%d body=%s", resp.StatusCode, string(body))
		logger.ErrorString("Inference", "OpenAI.ChatGenerateStream", err.Error())
		return "", "", err
	}
	defer resp.Body.Close()
	return consumeRawSSEStream(resp.Body, onAppend, onThinkAppend)
}
