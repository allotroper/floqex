package openai

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/sashabaranov/go-openai"
)

func consumeRawSSEStream(body io.Reader, onAppend func(text string) error, onThinkAppend func(text string) error) (string, string, error) {
	var full strings.Builder
	var thinkFull strings.Builder
	reader := bufio.NewReader(body)
	lines := make([]string, 0, 4)

	flushEvent := func() (bool, error) {
		if len(lines) == 0 {
			return false, nil
		}
		data := strings.Join(lines, "")
		lines = lines[:0]
		if data == "[DONE]" {
			return true, nil
		}
		var chunk openai.ChatCompletionStreamResponse
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return false, nil
		}
		appendText := ""
		thinkText := ""
		if len(chunk.Choices) > 0 {
			appendText = chunk.Choices[0].Delta.Content
			thinkText = chunk.Choices[0].Delta.ReasoningContent
		}
		if thinkText != "" {
			thinkFull.WriteString(thinkText)
			if onThinkAppend != nil {
				if err := onThinkAppend(thinkText); err != nil {
					return false, err
				}
			}
		}
		if appendText != "" {
			full.WriteString(appendText)
			if onAppend != nil {
				if err := onAppend(appendText); err != nil {
					return false, err
				}
			}
		}
		return false, nil
	}

	for {
		line, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", "", err
		}
		line = strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(line, "data:") {
			lines = append(lines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
		if line == "" || errors.Is(err, io.EOF) {
			done, flushErr := flushEvent()
			if flushErr != nil {
				return "", "", flushErr
			}
			if done || errors.Is(err, io.EOF) {
				return full.String(), thinkFull.String(), nil
			}
		}
	}
}
