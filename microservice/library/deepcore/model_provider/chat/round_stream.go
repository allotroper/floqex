package chat

import (
	"bufio"
	"bytes"
	"io"
	"strings"
	"unicode/utf8"
)

// streamedTurn is local to one request. Metadata and calls stay private until
// the complete turn is validated. Preview strings are never accumulated.
type streamedTurn struct {
	turn          Turn
	text          strings.Builder
	onText        func(string) error
	onThinking    func(string) error
	thinkingBytes int
}

// Cap the preview independently, without cutting a UTF-8 rune or aborting
// generation of the user's answer or the accompanying tool calls.
func (s *streamedTurn) emitThinking(text string) error {
	const limit = 128 << 10
	if s.onThinking == nil || s.thinkingBytes >= limit || text == "" {
		return nil
	}
	if remaining := limit - s.thinkingBytes; len(text) > remaining {
		for remaining > 0 && !utf8.RuneStart(text[remaining]) {
			remaining--
		}
		s.thinkingBytes = limit
		text = text[:remaining]
		if text == "" {
			return nil
		}
	} else {
		s.thinkingBytes += len(text)
	}
	return s.onThinking(text)
}

func (s *streamedTurn) emit(text string) error {
	if text == "" {
		return nil
	}
	if s.text.Len()+len(text) > roundLimit {
		return errInvalid
	}
	s.text.WriteString(text)
	return s.onText(text)
}

func readRound(body io.Reader, provider string, round int, onText, onThinking func(string) error) (Turn, error) {
	if onText == nil {
		return (&streamedTurn{}).readCompleteRound(body, provider, round)
	}
	s := &streamedTurn{onText: onText, onThinking: onThinking}
	// Some compatible endpoints ignore stream=true and send a JSON response.
	// Detect it without buffering SSE or retrying the model call.
	r := bufio.NewReader(body)
	for i := 0; ; i++ {
		b, err := r.ReadByte()
		if err != nil || i >= roundLimit {
			return Turn{}, errInvalid
		}
		if b == ' ' || b == '\r' || b == '\n' || b == '\t' {
			continue
		}
		if err := r.UnreadByte(); err != nil {
			return Turn{}, errInvalid
		}
		if b == '{' {
			s.onText = nil // A complete JSON response is not a text delta.
			return s.readCompleteRound(r, provider, round)
		}
		break
	}
	var decode func([]byte) (bool, error)
	switch provider {
	case "openai":
		decode = s.chatChunk
	case "openai-responses":
		decode = (&responseStream{streamedTurn: s}).chunk
	case "anthropic":
		decode = (&messagesStream{streamedTurn: s}).chunk
	case "gemini":
		decode = func(data []byte) (bool, error) {
			part, done, err := s.geminiChunk(data, round, len(s.turn.Calls))
			if err != nil {
				return false, err
			}
			s.turn.Calls = append(s.turn.Calls, part.Calls...)
			return done, s.emit(part.Text)
		}
	default:
		return Turn{}, ErrRoundInput
	}
	err := readStream(r, func(data []byte) (bool, error) {
		// Text-only gateways may omit finish_reason. A batch of tool calls
		// always requires an explicit, matching terminal status.
		if provider == "openai" && bytes.Equal(bytes.TrimSpace(data), []byte("[DONE]")) {
			if len(s.turn.Calls) != 0 {
				return false, errIncomplete
			}
			return true, nil
		}
		if len(data) > roundLimit || !uniqueJSON(data) {
			return false, errInvalid
		}
		done, err := decode(data)
		if len(s.turn.Calls) > 64 {
			return false, errInvalid
		}
		return done, err
	})
	if err != nil {
		return Turn{}, err
	}
	s.turn.Text = s.text.String()
	return s.turn, nil
}
