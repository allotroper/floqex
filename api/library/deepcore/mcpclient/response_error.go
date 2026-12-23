package mcpclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ErrorDetail contains only displayable fields, never the response body,
// headers, request arguments or JSON-RPC error.data.
type ErrorDetail struct {
	Message    string `json:"error_message"`
	HTTPStatus int    `json:"mcp_http_status"`
	RPCCode    *int   `json:"mcp_rpc_code,omitempty"`
}

type responseError struct {
	cause  error
	detail ErrorDetail
}

// Keep server-controlled text out of logs and ordinary error formatting.
func (e *responseError) Error() string { return e.cause.Error() }
func (e *responseError) Unwrap() error { return e.cause }

func ServerResponse(err error) (ErrorDetail, bool) {
	if e, ok := errors.AsType[*responseError](err); ok {
		return e.detail, true
	}
	return ErrorDetail{}, false
}

type rpcError struct {
	Code    *int   `json:"code"`
	Message string `json:"message"`
}

// Do not forward arbitrary JSON fields (e.g. debug dumps, request headers).
func objectMessage(body []byte) string {
	var fields map[string]json.RawMessage
	if !safeObject(body, "", false) || json.Unmarshal(body, &fields) != nil {
		return ""
	}
	for _, key := range []string{"message", "error_description", "detail", "error", "text", "title"} {
		var text string
		if json.Unmarshal(fields[key], &text) == nil && strings.TrimSpace(text) != "" {
			return text
		}
	}
	var nested struct{ Message string }
	if json.Unmarshal(fields["error"], &nested) == nil {
		return nested.Message
	}
	return ""
}

func (s *session) httpFailure(resp *http.Response, id int) error {
	cause := ErrUnavailable
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		cause = ErrCredential
	}
	body, err := bounded(resp.Body)
	if err != nil {
		return cause
	}
	body = bytes.TrimSpace(body)
	format, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if bytes.HasPrefix(body, []byte("{")) {
		var reply struct {
			ID      json.RawMessage
			JSONRPC string
			Error   json.RawMessage
		}
		if !safeObject(body, "", false) {
			return cause
		}
		if json.Unmarshal(body, &reply) != nil {
			return cause
		}
		if reply.JSONRPC != "" && len(reply.ID) > 0 && string(reply.ID) != "null" && string(reply.ID) != strconv.Itoa(id) {
			return cause
		}
		var rpc rpcError
		if json.Unmarshal(reply.Error, &rpc) == nil && rpc.Message != "" {
			return s.failure(cause, resp.StatusCode, rpc.Code, rpc.Message)
		}
		return s.failure(cause, resp.StatusCode, nil, objectMessage(body))
	}
	if format == "text/plain" || format == "" {
		return s.failure(cause, resp.StatusCode, nil, string(body))
	}
	return cause
}

var (
	authValue   = regexp.MustCompile(`(?i)\b(?:bearer|basic)\s+[^\s,;"]+`)
	secretField = regexp.MustCompile(`(?i)["']?[\w-]*(?:api[_ -]?key|token|secret|password|passwd|authorization|cookie|session[_-]?id)["']?\s*[:=]\s*[^\n]*`)
	keyValue    = regexp.MustCompile(`(?i)\b(?:flq_|sk-|eyJ)[A-Za-z0-9_.-]{8,}`)
	webAddress  = regexp.MustCompile(`(?i)https?://[^\s<>"']+`)
	numberValue = regexp.MustCompile(`-?[0-9]+(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?`)
	escapedByte = regexp.MustCompile(`(?i)\\(?:u[0-9a-f]{4}|x[0-9a-f]{2})`)
)

func printable(text string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			return -1
		}
		return r
	}, text)
}

// Replace input values in one pass, longest first. Substitutions must not
// become input to later replacements (including repeated single characters).
func (s *session) redactInputs(text string) string {
	var values []string
	numbers := make(map[string]bool)
	add := func(value string) {
		trimmed := strings.TrimSpace(printable(value))
		if trimmed == "" {
			return
		}
		quoted, _ := json.Marshal(value)
		values = append(values, trimmed, string(quoted[1:len(quoted)-1]), url.QueryEscape(value), url.PathEscape(value))
	}
	add(s.token)
	add(s.id)
	if s.arguments != nil {
		var args map[string]any
		dec := json.NewDecoder(bytes.NewReader(s.arguments))
		dec.UseNumber()
		if dec.Decode(&args) != nil {
			return ""
		}
		var visit func(any)
		visit = func(v any) {
			switch x := v.(type) {
			case string:
				add(x)
			case json.Number:
				numbers[x.String()] = true
			case map[string]any:
				for _, child := range x {
					visit(child)
				}
			case []any:
				for _, child := range x {
					visit(child)
				}
			}
		}
		visit(args)
	}
	slices.SortFunc(values, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	var pairs []string
	for _, value := range slices.Compact(values) {
		if strings.Contains(text, value) {
			pairs = append(pairs, value, "[已隐藏]")
		}
	}
	if len(pairs) > 0 {
		text = strings.NewReplacer(pairs...).Replace(text)
	}
	// A result count of 5 must not obscure e.g. an HTTP 503.
	if len(numbers) > 0 {
		text = numberValue.ReplaceAllStringFunc(text, func(n string) string {
			if numbers[n] {
				return "[已隐藏]"
			}
			return n
		})
	}
	return text
}

// Redact before truncation so neither a credential nor an echoed argument
// can straddle the display limit. Reject large or binary diagnostics.
func (s *session) failure(cause error, status int, code *int, text string) error {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "{") {
		text = strings.TrimSpace(objectMessage([]byte(text)))
	}
	if len(text) > 64<<10 || !utf8.ValidString(text) || strings.ContainsRune(text, 0) || escapedByte.MatchString(text) ||
		strings.HasPrefix(text, "<") || strings.HasPrefix(text, "[{") || strings.HasPrefix(text, "{") {
		return cause
	}
	// Normalize both sides identically and hide whole argument values before
	// removing URLs or tokens that may be part of those same values.
	text = s.redactInputs(printable(text))
	if s.apiKeyHeader != "" {
		// A server may echo only part of a key alongside the header name.
		field := regexp.MustCompile(`(?i)["']?` + regexp.QuoteMeta(s.apiKeyHeader) + `["']?\s*[:=]\s*[^\n]*`)
		text = field.ReplaceAllString(text, "[已隐藏]")
	}
	text = webAddress.ReplaceAllString(text, "[链接已隐藏]")
	text = authValue.ReplaceAllString(text, "[已隐藏]")
	text = secretField.ReplaceAllString(text, "[已隐藏]")
	text = keyValue.ReplaceAllString(text, "[已隐藏]")
	text = strings.TrimSpace(text)
	if text == "" || echoes(text, s.token) || echoes(text, s.id) {
		return cause
	}
	if len(text) > 2048 {
		end := 2048 - len("…")
		for !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[:end] + "…"
	}
	return &responseError{cause: cause, detail: ErrorDetail{Message: text, HTTPStatus: status, RPCCode: code}}
}
