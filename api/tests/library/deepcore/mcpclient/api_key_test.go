package mcpclient_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
)

func TestMCPAPIKeyHeader(t *testing.T) {
	for _, name := range []string{"X-API-Key", "X-API", "X-Project-ID", "Client-Id", "Vendor-Version", "api-key", "Apikey", "X-Auth-Token", "X-My-Key", "custom-SECRET", "client-auth", strings.Repeat("x", 60) + "-key"} {
		if got, err := mcpclient.NormalizeAPIKeyHeader(name); err != nil || got != strings.ToLower(name) {
			t.Errorf("valid API key header rejected: %q", name)
		}
	}
	for _, name := range []string{
		"", "Host", "Authorization", "Cookie", "Content-Length", "Content-Type", "MCP-Session-Id", "x-other\r\nx-key",
		" x-key", "x-key ", "x--key", "x_key", "-x-key", "1-key", "x-Key", strings.Repeat("x", 61) + "-key",
		"Cookie2", "Accept", "Accept-Encoding", "Connection", "Transfer-Encoding", "Upgrade", "TE", "Keep-Alive",
		"X-Rewrite-URL", "X-Forwarded-For", "Forwarded", "X-Real-IP", "User-Agent", "Origin", "Referer",
		"Proxy-Key", "Sec-WebSocket-Key", "Mcp-Secret", "X-Forwarded-Auth", "X-Original-Token", "X-Http-Key",
		"X-Proxy-Auth", "x-real-token", "access-control-auth", "websocket-key", "idempotency-key",
		"x-idempotency-key", "cache-key", "x-cache-key", "surrogate-key", "lock-token",
	} {
		if c, err := mcpclient.New().WithAPIKeyHeader(name); c != nil || !errors.Is(err, mcpclient.ErrCredential) {
			t.Errorf("accepted unsafe API key header: %q", name)
		}
	}

	const key = "fixture-private-key"
	var hits, deletes, calls atomic.Int32
	base := mcpclient.NewWithNetwork(network(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.RequestURI() != "/mcp" || r.Header.Get("Authorization") != "" || len(r.Header.Values("X-Api-Key")) != 1 || r.Header.Get("X-Api-Key") != key {
			t.Error("missing, duplicated or misrouted API key")
		}
		if r.Method == http.MethodDelete {
			if r.Header.Get("MCP-Session-Id") != "session" {
				t.Error("cleanup missing session")
			}
			deletes.Add(1)
			return
		}
		var q rpcRequest
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			t.Error("invalid request")
			return
		}
		switch q.Method {
		case "server/discover":
			w.WriteHeader(http.StatusBadRequest)
		case "initialize":
			w.Header().Set("MCP-Session-Id", "session")
			reply(w, q.ID, `{"protocolVersion":"2025-11-25","capabilities":{"tools":{}}}`)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			reply(w, q.ID, `{"tools":[`+item+`]}`)
		case "tools/call":
			calls.Add(1)
			reply(w, q.ID, `{"content":[{"type":"text","text":"found"}]}`)
		default:
			t.Error("unexpected method")
		}
	}))
	client, err := base.WithAPIKeyHeader("X-API-Key")
	if err != nil {
		t.Fatal(err)
	}
	client = client.WithAllowedHosts([]string{"example.com"}, false)
	for _, invalid := range []string{"", "Bearer " + key, "key\nx: invalid", strings.Repeat("x", 4097)} {
		if _, err := client.ListTools(t.Context(), endpoint, invalid); !errors.Is(err, mcpclient.ErrCredential) || hits.Load() != 0 {
			t.Fatal("empty or malformed API key reached the network")
		}
	}
	if tools, err := client.ListTools(t.Context(), endpoint, key); err != nil || len(tools) != 1 {
		t.Fatal("API key discovery failed", err)
	}
	out, err := client.CallToolChecked(t.Context(), endpoint, key, "lookup", json.RawMessage("{}"), func([]mcpclient.Tool) error { return nil })
	if err != nil || out != "found" || calls.Load() != 1 || deletes.Load() != 2 {
		t.Fatal("API key call or session close failed", err)
	}

	t.Run("custom-header-isolation", func(t *testing.T) {
		parent := mcpclient.NewWithNetwork(network(t, func(w http.ResponseWriter, r *http.Request) {
			header := r.Header.Get("X-Client-Id")
			if header == "" {
				if r.Header.Get("Authorization") != "Bearer "+bearer {
					t.Error("bearer client was changed")
				}
			} else if header != key || r.Header.Get("Authorization") != "" {
				t.Error("custom header leaked into bearer authentication")
			}
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, "denied "+header+"\nX-Client-Id: partial-private-value")
		}))
		custom, err := parent.WithAPIKeyHeader("x-client-id")
		if err != nil {
			t.Fatal(err)
		}
		for _, request := range []struct {
			client *mcpclient.Client
			secret string
		}{{custom, key}, {parent, bearer}} {
			_, err := request.client.ListTools(t.Context(), endpoint, request.secret)
			detail, ok := mcpclient.ServerResponse(err)
			if !errors.Is(err, mcpclient.ErrCredential) || !ok || !strings.HasPrefix(detail.Message, "denied") ||
				strings.Contains(detail.Message, key) || request.client == custom && strings.Contains(detail.Message, "partial-private") {
				t.Fatal("unsafe authentication error")
			}
		}
	})
}
