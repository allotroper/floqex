package mcpclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	currentVersion = "2026-07-28"
	legacyVersion  = "2025-11-25"
	maxResponse    = 1 << 20
)

var errLegacy = errors.New("MCP handshake required")

// A session belongs to one discovery (including all pages) or one call.
// Never share its identity or authorization across clients or operations.
type session struct {
	client                       *http.Client
	endpoint, token, version, id string
	apiKeyHeader                 string
	arguments                    json.RawMessage
	seq                          int
}

func (s *session) start(ctx context.Context) error {
	s.version = currentVersion
	raw, err := s.request(ctx, "server/discover", map[string]any{})
	if errors.Is(err, errLegacy) {
		s.version = ""
		raw, err = s.request(ctx, "initialize", map[string]any{
			"protocolVersion": legacyVersion, "clientInfo": clientInfo(), "capabilities": map[string]any{},
		})
	}
	if err != nil {
		return err
	}
	var info struct {
		ProtocolVersion   string
		SupportedVersions []string
		Capabilities      struct{ Tools map[string]json.RawMessage }
	}
	if json.Unmarshal(raw, &info) != nil || info.Capabilities.Tools == nil {
		return ErrProtocol
	}
	if s.version == currentVersion {
		if !slices.Contains(info.SupportedVersions, currentVersion) {
			return ErrProtocol
		}
		return nil
	}
	switch info.ProtocolVersion {
	case legacyVersion, "2025-06-18", "2025-03-26":
		s.version = info.ProtocolVersion
	default:
		return ErrProtocol
	}
	_, err = s.post(ctx, "notifications/initialized", nil, 0)
	return err
}

func clientInfo() map[string]string { return map[string]string{"name": "floqex", "version": "1"} }

func (s *session) request(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.seq++
	raw, err := s.post(ctx, method, params, s.seq)
	if ctx.Err() != nil {
		// Modern HTTP uses stream closure as cancellation. Legacy versions
		// require an explicit notification, but initialize is not cancellable.
		if s.version != "" && s.version != currentVersion {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			defer cancel()
			_, _ = s.post(cleanup, "notifications/cancelled", map[string]any{"requestId": s.seq}, 0)
		}
		return nil, ctx.Err()
	}
	return raw, err
}

func (s *session) close() {
	if s.id == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, s.endpoint, nil)
	if err != nil {
		return
	}
	s.headers(req)
	if response, err := s.client.Do(req); err == nil {
		response.Body.Close()
	}
}

func (s *session) headers(req *http.Request) {
	req.Header.Set("Accept", "application/json, text/event-stream")
	if s.version != "" {
		req.Header.Set("MCP-Protocol-Version", s.version)
	}
	if s.id != "" {
		req.Header.Set("MCP-Session-Id", s.id)
	}
	if s.apiKeyHeader != "" {
		req.Header.Set(s.apiKeyHeader, s.token)
	} else if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
}

func (s *session) post(ctx context.Context, method string, params map[string]any, id int) (json.RawMessage, error) {
	if s.version == currentVersion {
		params["_meta"] = map[string]any{
			"io.modelcontextprotocol/protocolVersion":    currentVersion,
			"io.modelcontextprotocol/clientInfo":         clientInfo(),
			"io.modelcontextprotocol/clientCapabilities": map[string]any{},
		}
	}
	msg := map[string]any{"jsonrpc": "2.0", "method": method}
	if id != 0 {
		msg["id"] = id
	}
	if params != nil {
		msg["params"] = params
	}
	body, err := json.Marshal(msg)
	if err != nil {
		return nil, ErrProtocol
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, ErrEndpoint
	}
	req.GetBody = nil // tools/call must not be replayed on transport failure.
	s.headers(req)
	req.Header.Set("Content-Type", "application/json")
	if s.version == currentVersion {
		req.Header.Set("Mcp-Method", method)
		if method == "tools/call" {
			req.Header.Set("Mcp-Name", params["name"].(string))
		}
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer resp.Body.Close()
	if method == "server/discover" && resp.StatusCode == http.StatusBadRequest {
		// Only this side-effect-free discovery probe can trigger fallback.
		b, err := bounded(resp.Body)
		if err != nil {
			return nil, err
		}
		var reply struct{ Error *struct{ Code int } }
		// Legacy servers may use generic implementation errors for a missing
		// session. HeaderMismatch and UnsupportedProtocolVersion are modern.
		if json.Unmarshal(b, &reply) == nil && reply.Error != nil && (reply.Error.Code == -32020 || reply.Error.Code == -32022) {
			return nil, ErrProtocol
		}
		return nil, errLegacy
	}
	if id == 0 && resp.StatusCode == http.StatusAccepted {
		return nil, nil
	}
	if resp.StatusCode >= 400 && resp.StatusCode < 600 {
		return nil, s.httpFailure(resp, id)
	}
	if resp.StatusCode != http.StatusOK || id == 0 {
		return nil, ErrUnavailable
	}
	if ids := resp.Header.Values("MCP-Session-Id"); len(ids) > 0 {
		if len(ids) != 1 || !visibleASCII(ids[0], 1024) {
			return nil, ErrProtocol
		}
		if method == "initialize" {
			s.id = ids[0]
		} else if s.version != currentVersion && ids[0] != s.id {
			return nil, ErrProtocol
		}
	}
	format, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil {
		return nil, ErrProtocol
	}
	switch format {
	case "application/json":
		b, err := bounded(resp.Body)
		if err != nil {
			return nil, err
		}
		return s.parseReply(b, method, id)
	case "text/event-stream":
		return s.readEvents(resp.Body, method, id)
	default:
		return nil, ErrProtocol
	}
}

func bounded(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxResponse+1))
	if err != nil || len(b) > maxResponse {
		return nil, ErrProtocol
	}
	return b, nil
}

func (s *session) parseReply(b []byte, method string, id int) (json.RawMessage, error) {
	var m struct {
		JSONRPC string
		ID      json.RawMessage
		Method  string
		Result  json.RawMessage
		Error   *rpcError
	}
	if !safeObject(b, "", false) || json.Unmarshal(b, &m) != nil || m.JSONRPC != "2.0" {
		return nil, ErrProtocol
	}
	if len(m.ID) == 0 && strings.HasPrefix(m.Method, "notifications/") && m.Result == nil && m.Error == nil {
		return nil, nil
	}
	if string(m.ID) != strconv.Itoa(id) || m.Method != "" {
		return nil, ErrProtocol
	}
	if m.Error != nil {
		if m.Result != nil || m.Error.Code == nil {
			return nil, ErrProtocol
		}
		if method == "server/discover" && *m.Error.Code == -32601 {
			return nil, errLegacy
		}
		return nil, s.failure(ErrProtocol, http.StatusOK, m.Error.Code, m.Error.Message)
	}
	var result struct{ ResultType string }
	if len(m.Result) == 0 || m.Result[0] != '{' || json.Unmarshal(m.Result, &result) != nil ||
		(result.ResultType != "" && result.ResultType != "complete") {
		return nil, ErrProtocol
	}
	return m.Result, nil
}

func (s *session) readEvents(body io.Reader, method string, id int) (json.RawMessage, error) {
	r := &io.LimitedReader{R: body, N: maxResponse + 1}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(nil, maxResponse)
	var event []byte
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			if len(event) == 0 {
				continue
			}
			result, err := s.parseReply(event, method, id)
			if err != nil || result != nil {
				return result, err
			}
			event = event[:0]
		} else if field, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			if len(event) > 0 {
				event = append(event, '\n')
			}
			event = append(event, bytes.TrimPrefix(field, []byte(" "))...)
		}
	}
	return nil, ErrProtocol
}
