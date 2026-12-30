// Package chat translates Floqex's generation calls to native provider
// protocols. Only this layer handles upstream HTTP, credentials and SSE.
package chat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/base"
)

var ErrToolsUnsupported = errors.New("model does not support tool calls")

func rejectsTools(res *http.Response) bool {
	if res.StatusCode != 400 && res.StatusCode != 422 {
		return false
	}
	var payload struct {
		Error struct {
			Message string
			Code    string
			Param   string
		}
	}
	if json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&payload) != nil {
		return false
	}
	e := payload.Error
	msg := strings.ToLower(e.Message)
	tool := e.Param == "tools" || strings.Contains(msg, "tool") || strings.Contains(msg, "function calling")
	return tool && (e.Code == "unsupported_parameter" || strings.Contains(msg, "not supported") || strings.Contains(msg, "does not support") || strings.Contains(msg, "unsupported") || strings.Contains(msg, "不支持"))
}

type protocol struct {
	name    string
	request func(input, bool) (request, error)
	decode  func(*output, []byte, bool) (bool, error)
}

const dashscopeProtocolName = "DashScope"

var protocols = map[string]protocol{
	"openai":           {"OpenAI Chat Completions", completionsRequest, decodeCompletions},
	"dashscope":        {dashscopeProtocolName, dashscopeCompletionsRequest, decodeCompletions},
	"openai-responses": {"OpenAI Responses", responsesRequest, decodeResponses},
	"anthropic":        {"Anthropic Messages", messagesRequest, decodeMessages},
	"gemini":           {"Gemini API", geminiRequest, decodeGemini},
}

func New(name string) (base.ChatProviderInterface, error) {
	p, ok := protocols[strings.ToLower(strings.TrimSpace(name))]
	if !ok {
		return nil, errors.New("unsupported chat protocol")
	}
	return p, nil
}

type settings struct {
	MaxTokens   int      `json:"max_tokens"`
	Temperature *float64 `json:"temperature"`
	TopP        *float64 `json:"top_p"`
	Thinking    *bool    `json:"enable_thinking"`
	Template    struct {
		Thinking *bool `json:"enable_thinking"`
	} `json:"chat_template_kwargs"`
}

type input struct {
	model, system, user, key string
	baseURL                  *url.URL
	images                   []base.ImageInput
	settings
}

func parseInput(raw base.ChatGenerateInput) (input, error) {
	i := input{
		model:  strings.TrimSpace(raw.Model),
		system: strings.TrimSpace(raw.SystemPrompt),
		user:   strings.TrimSpace(raw.UserPrompt),
		key:    strings.TrimSpace(raw.SecretKey),
		images: raw.Images,
	}
	if err := validateImages(i.images); err != nil {
		return i, err
	}
	if i.user == "" {
		i.user = strings.TrimSpace(raw.Prompt)
	}
	if i.model == "" || (i.user == "" && len(i.images) == 0) || i.key == "" || strings.ContainsAny(i.key, "\r\n") {
		return i, errors.New("model, prompt and API key are required")
	}
	host := strings.TrimRight(strings.TrimSpace(raw.Host), "/")
	u, err := url.Parse(host)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(host, "?#") {
		return i, errors.New("invalid provider base URL")
	}
	i.baseURL = u
	if cfg := strings.TrimSpace(raw.ModelConfigs); cfg != "" {
		if err := json.Unmarshal([]byte(cfg), &i.settings); err != nil {
			return i, errors.New("invalid model settings")
		}
	}
	if i.MaxTokens < 0 ||
		i.Temperature != nil && (*i.Temperature < 0 || *i.Temperature > 2) ||
		i.TopP != nil && (*i.TopP < 0 || *i.TopP > 1) {
		return i, errors.New("model settings out of range")
	}
	if i.Thinking == nil {
		i.Thinking = i.Template.Thinking
	}
	return i, nil
}

func (i input) thinking() bool { return i.Thinking != nil && *i.Thinking }

type object = map[string]any

type request struct {
	path    string
	headers http.Header
	body    object
}

type output struct {
	answer, thought   strings.Builder
	onText, onThought func(string) error
}

func (out *output) append(text string, thinking bool) error {
	if text == "" {
		return nil
	}
	buf, send := &out.answer, out.onText
	if thinking {
		buf, send = &out.thought, out.onThought
	}
	buf.WriteString(text)
	if send != nil {
		return send(text)
	}
	return nil
}

type HTTPError int

func (e HTTPError) Error() string { return fmt.Sprintf("provider HTTP %d", int(e)) }

var (
	ErrUnreachable = errors.New("failed to reach provider")
	ErrOutputLimit = errors.New("model output limit reached")
	errInvalid     = errors.New("invalid model response")
	errUpstream    = errors.New("provider reported a generation error")
	errIncomplete  = errors.New("generation interrupted or output limit reached")
	chatClient     = &http.Client{Timeout: 10 * time.Minute, CheckRedirect: rejectRedirect}
	// Text-only Harness rounds follow the caller's deadline.
	roundClient = &http.Client{CheckRedirect: rejectRedirect}
)

// A redirect must never forward a workspace API key to another service.
func rejectRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func (p protocol) ChatGenerate(ctx context.Context, raw base.ChatGenerateInput) (string, string, error) {
	return p.generate(ctx, raw, false, &output{})
}

func (p protocol) ChatGenerateStream(ctx context.Context, raw base.ChatGenerateInput, onText, onThought func(string) error) (string, string, error) {
	return p.generate(ctx, raw, true, &output{onText: onText, onThought: onThought})
}

func (p protocol) send(ctx context.Context, client *http.Client, i input, spec request, stream bool) (io.ReadCloser, error) {
	payload, err := json.Marshal(spec.body)
	if err != nil {
		return nil, err
	}
	if len(i.images) > 0 && len(payload) > maxImageBodyBytes {
		return nil, ErrImageLimit
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, i.baseURL.String()+spec.path, bytes.NewReader(payload))
	if err != nil {
		return nil, errors.New("invalid model endpoint")
	}
	req.Header = spec.headers
	req.Header.Set("Content-Type", "application/json")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%s: %w", p.name, context.DeadlineExceeded)
		}
		return nil, fmt.Errorf("%s: %w", p.name, ErrUnreachable)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		defer res.Body.Close()
		if spec.body["tools"] != nil && rejectsTools(res) {
			return nil, ErrToolsUnsupported
		}
		return nil, fmt.Errorf("%s: %w", p.name, HTTPError(res.StatusCode))
	}
	return res.Body, nil
}

func (p protocol) generate(ctx context.Context, raw base.ChatGenerateInput, stream bool, out *output) (string, string, error) {
	i, err := parseInput(raw)
	if err != nil {
		return "", "", err
	}
	// DashScope requires SSE for thinking-enabled models. Aggregate it
	// internally for callers using the unary API.
	stream = stream || p.name == dashscopeProtocolName && i.thinking()
	body, err := p.open(ctx, i, stream, nil)
	if err != nil {
		return "", "", err
	}
	defer body.Close()
	if stream {
		err = readStream(body, func(data []byte) (bool, error) { return p.decode(out, data, true) })
	} else {
		// Bound the complete response before decoding. Do not forward a provider
		// error body, which can echo the incoming prompt or credentials.
		const limit = 16 << 20
		data, e := io.ReadAll(io.LimitReader(body, limit+1))
		if e != nil || len(data) > limit {
			err = errInvalid
		} else {
			_, err = p.decode(out, data, false)
		}
	}
	if ctx.Err() != nil {
		return "", "", ctx.Err()
	}
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", p.name, err)
	}
	if strings.TrimSpace(out.answer.String()) == "" {
		return "", "", fmt.Errorf("%s: model returned no text", p.name)
	}
	return out.answer.String(), out.thought.String(), nil
}

// Stop only at a protocol's terminal event. EOF after a delta is not success.
func readStream(body io.Reader, decode func([]byte) (bool, error)) error {
	const limit = 16 << 20
	scanner := bufio.NewScanner(io.LimitReader(body, 64<<20))
	scanner.Buffer(nil, limit)
	var data []byte
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			if len(data) == 0 {
				continue
			}
			done, err := decode(data)
			if err != nil || done {
				return err
			}
			data = data[:0]
			continue
		}
		if value, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			if len(data)+len(value)+1 > limit {
				return errInvalid
			}
			if len(data) > 0 {
				data = append(data, '\n')
			}
			data = append(data, bytes.TrimPrefix(value, []byte(" "))...)
		} else if bytes.HasPrefix(line, []byte("event:")) && strings.TrimSpace(string(line[6:])) == "error" {
			return errUpstream
		}
	}
	if scanner.Err() != nil {
		return errIncomplete
	}
	if len(data) > 0 {
		if done, err := decode(data); done || err != nil {
			return err
		}
	}
	return errIncomplete
}
