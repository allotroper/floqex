package mcpclient_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
)

func TestMCPServerResponse(t *testing.T) {
	const args = `{"limit":5,"query":"  sensitive contact\t https://example.org  ","input":["private-arg",{"nested":"private word","count":1234567}],"prefix":"private-"}`
	for _, tt := range []struct {
		name, format, body string
		status             int
		cause              error
		want               string
		rpc                int
	}{
		{"tool", "application/json", `{"jsonrpc":"2.0","id":2,"result":{"isError":true,"content":[{"type":"text","text":"上游繁忙"},{"type":"image","data":"private-image"},{"type":"text","text":"请稍后重试"}],"_meta":{"debug":"private-log"}}}`, 200, mcpclient.ErrTool, "上游繁忙\n请稍后重试", 0},
		{"structured", "application/json", `{"jsonrpc":"2.0","id":2,"result":{"isError":true,"structuredContent":{"error":{"message":"资源不存在"},"headers":"private-header"}}}`, 200, mcpclient.ErrTool, "资源不存在", 0},
		{"rpc-stream", "text/event-stream", "data: " + `{"jsonrpc":"2.0","id":2,"error":{"code":-32602,"message":"缺少必填参数","data":{"parameters":"private-params"}}}` + "\n\n", 200, mcpclient.ErrProtocol, "缺少必填参数", -32602},
		{"plain", "text/plain", "service down", 503, mcpclient.ErrUnavailable, "service down", 0},
		{"echo-with-url", "text/plain", "搜索失败 sensitive contact\t https://example.org", 400, mcpclient.ErrUnavailable, "搜索失败 [已隐藏]", 0},
		{"count-and-status", "text/plain", "HTTP 503, limit 5", 503, mcpclient.ErrUnavailable, "HTTP 503, limit [已隐藏]", 0},
		{"http-rpc", "application/json", `{"jsonrpc":"2.0","id":2,"error":{"message":"rate limited","code":-32001,"data":"private-log"}}`, 429, mcpclient.ErrUnavailable, "rate limited", -32001},
		{"http-auth", "application/problem+json", `{"detail":"授权已过期","headers":{"authorization":"private-secret"}}`, 401, mcpclient.ErrCredential, "授权已过期", 0},
		{"echo", "application/json", `{"jsonrpc":"2.0","id":2,"result":{"isError":true,"content":[{"type":"text","text":"错误 private-arg private+word 1234567 fixture-\u0070rivate-token"}]}}`, 200, mcpclient.ErrTool, "错误 [已隐藏] [已隐藏] [已隐藏] [已隐藏]", 0},
		{"double-escaped", "text/plain", `fixture-\u0070rivate-token`, 503, mcpclient.ErrUnavailable, "", 0},
		{"secrets", "text/plain", "invalid Bearer private-key\nhttps://example.com/?key=private-data\nAPI_KEY=private-secret\nflq_1234567890", 403, mcpclient.ErrCredential, "invalid [已隐藏]\n[链接已隐藏]\n[已隐藏]\n[已隐藏]", 0},
		{"mismatched-id", "application/json", `{"jsonrpc":"2.0","id":3,"error":{"code":-1,"message":"private-message"}}`, 200, mcpclient.ErrProtocol, "", 0},
		{"ambiguous", "application/json", `{"jsonrpc":"2.0","id":2,"result":{},"error":{"code":-1,"message":"private-message"}}`, 200, mcpclient.ErrProtocol, "", 0},
		{"html", "text/html", "<html>private-content</html>", 500, mcpclient.ErrUnavailable, "", 0},
		{"bad-json", "application/json", `{"message":"private-content","message":"duplicate"}`, 502, mcpclient.ErrUnavailable, "", 0},
		{"truncation", "text/plain", strings.Repeat("限", 681) + "private-arg", 429, mcpclient.ErrUnavailable, strings.Repeat("限", 681) + "[…", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := modern(t, func(w http.ResponseWriter, q rpcRequest) {
				w.Header().Set("Content-Type", tt.format)
				w.WriteHeader(tt.status)
				io.WriteString(w, tt.body)
			})
			out, err := client.CallTool(t.Context(), endpoint, bearer, "lookup", json.RawMessage(args))
			if out != "" || !errors.Is(err, tt.cause) || err.Error() != tt.cause.Error() {
				t.Fatal("error classification changed or server data exposed")
			}
			detail, ok := mcpclient.ServerResponse(fmt.Errorf("wrapped: %w", err))
			if ok != (tt.want != "") || detail.Message != tt.want || !utf8.ValidString(detail.Message) || len(detail.Message) > 2048 ||
				ok && detail.HTTPStatus != tt.status || tt.rpc != 0 && (detail.RPCCode == nil || *detail.RPCCode != tt.rpc) {
				t.Fatal("missing, unbounded or unsafe server response")
			}
		})
	}
}
