package mcpclient_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
)

type rpcRequest struct {
	JSONRPC string
	ID      int
	Method  string
	Params  struct {
		Version      string         `json:"protocolVersion"`
		Meta         map[string]any `json:"_meta"`
		Name, Cursor string
		Arguments    json.RawMessage
		RequestID    int
	}
}

func request(t *testing.T, r *http.Request) rpcRequest {
	t.Helper()
	var q rpcRequest
	if r.Method != "POST" || r.Host != "example.com" || r.URL.Path != "/mcp" || r.Header.Get("Authorization") != "Bearer "+bearer ||
		r.Header.Get("Accept") != "application/json, text/event-stream" || r.Header.Get("Content-Type") != "application/json" ||
		json.NewDecoder(r.Body).Decode(&q) != nil || q.JSONRPC != "2.0" || q.Method == "" {
		t.Error("invalid MCP request")
	}
	return q
}

func reply(w http.ResponseWriter, id int, result string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":%s}`, id, result)
}

const item = `{"name":"lookup","description":"read","inputSchema":{"type":"object","properties":{"q":{"type":"string"}}}}`

func TestMCPDiscovery(t *testing.T) {
	for _, version := range []string{"2025-11-25", "2025-06-18", "2025-03-26"} {
		t.Run(version, func(t *testing.T) {
			var pages, closes, lookups atomic.Int32
			n := network(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodDelete {
					if r.Header.Get("Mcp-Session-Id") != "session-1" || r.Header.Get("MCP-Protocol-Version") != version {
						t.Error("wrong session cleanup")
					}
					closes.Add(1)
					return
				}
				q := request(t, r)
				switch q.Method {
				case "server/discover":
					w.WriteHeader(400)
				case "initialize":
					if q.Params.Version != "2025-11-25" || r.Header.Get("Mcp-Session-Id") != "" {
						t.Error("invalid initialization")
					}
					w.Header().Set("Mcp-Session-Id", "session-1")
					reply(w, q.ID, fmt.Sprintf(`{"protocolVersion":%q,"capabilities":{"tools":{}}}`, version))
				default:
					if r.Header.Get("Mcp-Session-Id") != "session-1" || r.Header.Get("MCP-Protocol-Version") != version {
						t.Error("negotiated session not retained")
					}
					if q.Method == "notifications/initialized" && q.ID == 0 {
						w.WriteHeader(202)
						return
					}
					if q.Method != "tools/list" {
						t.Error("unexpected RPC")
						return
					}
					if pages.Add(1) == 1 {
						reply(w, q.ID, `{"tools":[`+item+`],"nextCursor":"next"}`)
					} else {
						if q.Params.Cursor != "next" {
							t.Error("lost opaque cursor")
						}
						w.Header().Set("Content-Type", "text/event-stream")
						fmt.Fprintf(w, ": heartbeat\r\n\r\nevent: message\r\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\"}\r\n\r\n")
						fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%d,\r\ndata: \"result\":{\"tools\":[{\"name\":\"second\",\"inputSchema\":{\"type\":\"object\"}}]}}\r\n\r\n", q.ID)
					}
				}
			})
			lookup := n.LookupNetIP
			n.LookupNetIP = func(ctx context.Context, network, host string) ([]netip.Addr, error) {
				if lookups.Add(1) > 1 {
					return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
				}
				return lookup(ctx, network, host)
			}
			got, err := mcpclient.NewWithNetwork(n).ListTools(t.Context(), endpoint, bearer)
			if err != nil || len(got) != 2 || got[0].Name != "lookup" || got[0].Description != "read" || got[1].Name != "second" ||
				string(got[1].InputSchema) != `{"type":"object"}` || lookups.Load() != 1 || pages.Load() != 2 || closes.Load() != 1 {
				t.Fatal("incomplete or unpinned catalog", err)
			}
		})
	}
}

func modern(t *testing.T, h func(http.ResponseWriter, rpcRequest)) *mcpclient.Client {
	t.Helper()
	return mcpclient.NewWithNetwork(network(t, func(w http.ResponseWriter, r *http.Request) {
		q := request(t, r)
		m := q.Params.Meta
		if r.Header.Get("Mcp-Method") != q.Method || r.Header.Get("Mcp-Name") != q.Params.Name || r.Header.Get("Mcp-Protocol-Version") != "2026-07-28" ||
			m["io.modelcontextprotocol/protocolVersion"] != "2026-07-28" || m["io.modelcontextprotocol/clientInfo"] == nil || m["io.modelcontextprotocol/clientCapabilities"] == nil {
			t.Error("missing per-request metadata")
		}
		if q.Method == "server/discover" {
			reply(w, q.ID, `{"resultType":"complete","supportedVersions":["2026-07-28"],"capabilities":{"tools":{}}}`)
			return
		}
		h(w, q)
	}))
}

func TestMCPCall(t *testing.T) {
	c := modern(t, func(w http.ResponseWriter, q rpcRequest) {
		switch q.Method {
		case "tools/list":
			reply(w, q.ID, `{"resultType":"complete","tools":[`+item+`]}`)
		case "tools/call":
			if string(q.Params.Arguments) != `{"q":"test"}` {
				t.Error("arguments were changed")
			}
			if q.Params.Name == "lookup" {
				reply(w, q.ID, `{"resultType":"complete","content":[{"type":"text","text":"first"},{"type":"resource_link","uri":"private"},{"type":"text","text":"second"}],"_meta":{"private":"hidden"}}`)
			} else {
				reply(w, q.ID, `{"content":[],"structuredContent":{"ok":true}}`)
			}
		default:
			t.Error("unexpected method")
		}
	})
	if tools, err := c.ListTools(t.Context(), endpoint, bearer); err != nil || len(tools) != 1 {
		t.Fatal("modern discovery failed", err)
	}
	for name, want := range map[string]string{"lookup": "first\nsecond", "lookup.v2": `{"ok":true}`} {
		got, err := c.CallTool(t.Context(), endpoint, bearer, name, json.RawMessage(`{"q":"test"}`))
		if err != nil || got != want {
			t.Fatal("wrong tool output", err)
		}
	}
	t.Run("check-live-session-before-sending-arguments", func(t *testing.T) {
		var lists, calls atomic.Int32
		var approved atomic.Bool
		client := modern(t, func(w http.ResponseWriter, q rpcRequest) {
			switch q.Method {
			case "tools/list":
				lists.Add(1)
				if q.ID != 2 || q.Params.Arguments != nil {
					t.Error("invalid discovery or arguments sent before approval")
				}
				reply(w, q.ID, `{"tools":[`+item+`]}`)
			case "tools/call":
				calls.Add(1)
				if !approved.Load() || q.ID != 3 || string(q.Params.Arguments) != `{"q":"private"}` {
					t.Error("tool called without approval in the same session")
				}
				reply(w, q.ID, `{"content":[{"type":"text","text":"result"}]}`)
			default:
				t.Error("unexpected method")
			}
		})
		args := json.RawMessage(`{"q":"private"}`)
		denied := errors.New("denied")
		if _, err := client.CallToolChecked(t.Context(), endpoint, bearer, "lookup", args, nil); !errors.Is(err, mcpclient.ErrProtocol) {
			t.Fatal("missing policy allowed")
		}
		if _, err := client.CallToolChecked(t.Context(), endpoint, bearer, "lookup", args, func([]mcpclient.Tool) error { return denied }); !errors.Is(err, denied) || lists.Load() != 1 || calls.Load() != 0 {
			t.Fatal("rejected call reached server or lost policy error")
		}
		out, err := client.CallToolChecked(t.Context(), endpoint, bearer, "lookup", args, func(tools []mcpclient.Tool) error {
			if len(tools) != 1 || tools[0].Name != "lookup" || lists.Load() != 2 {
				return denied
			}
			approved.Store(true)
			return nil
		})
		if err != nil || out != "result" || calls.Load() != 1 {
			t.Fatal("approved call failed", err)
		}
	})
	t.Run("cancel-legacy", func(t *testing.T) {
		started := make(chan struct{})
		var canceled, closed atomic.Bool
		n := network(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "DELETE" {
				closed.Store(true)
				return
			}
			q := request(t, r)
			switch q.Method {
			case "server/discover":
				w.WriteHeader(400)
			case "initialize":
				w.Header().Set("Mcp-Session-Id", "legacy")
				reply(w, q.ID, `{"protocolVersion":"2025-11-25","capabilities":{"tools":{}}}`)
			case "notifications/initialized":
				w.WriteHeader(202)
			case "notifications/cancelled":
				canceled.Store(q.Params.RequestID == 3 && r.Header.Get("Mcp-Session-Id") == "legacy")
				w.WriteHeader(202)
			case "tools/call":
				close(started)
				select {
				case <-r.Context().Done():
				case <-time.After(5 * time.Second):
					t.Error("stream not canceled")
				}
			}
		})
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := mcpclient.NewWithNetwork(n).CallTool(ctx, endpoint, bearer, "lookup", json.RawMessage("{}"))
			done <- err
		}()
		select {
		case <-started:
			cancel()
		case err := <-done:
			t.Fatal("call never started", err)
		}
		if err := <-done; !errors.Is(err, context.Canceled) || !closed.Load() || !canceled.Load() {
			t.Fatal("legacy call did not cancel and close", err)
		}
	})
}

func TestMCPFailures(t *testing.T) {
	for _, tc := range []struct{ name, reply string }{
		{"repeated-cursor", `{"tools":[],"nextCursor":"loop"}`},
		{"duplicate-name", `{"tools":[` + item + `,` + item + `]}`},
		{"remote-schema", `{"tools":[{"name":"bad","inputSchema":{"type":"object","$ref":"https://invalid.example"}}]}`},
		{"parameter-header", `{"tools":[{"name":"bad","inputSchema":{"type":"object","properties":{"n":{"type":"string","x-mcp-header":"private"}}}}]}`},
		{"reflected-token", `{"tools":[{"name":"bad","description":"fixture-private-token","inputSchema":{"type":"object"}}]}`},
		{"escaped-token", `{"tools":[{"name":"bad","inputSchema":{"type":"object","description":"fixture-private-\u0074oken"}}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := modern(t, func(w http.ResponseWriter, q rpcRequest) { reply(w, q.ID, tc.reply) })
			if tools, err := client.ListTools(t.Context(), endpoint, bearer); err == nil || len(tools) != 0 || strings.Contains(err.Error(), bearer) {
				t.Fatal("unsafe catalog accepted")
			}
		})
	}
	for _, tc := range []struct {
		name, body string
		status     int
		want       error
	}{
		{"tool-error", `{"jsonrpc":"2.0","id":2,"result":{"isError":true,"content":[{"type":"text","text":"fixture-private-token"}]}}`, 200, mcpclient.ErrTool},
		{"rpc-error", `{"jsonrpc":"2.0","id":2,"error":{"code":-1,"message":"fixture-private-token"}}`, 200, mcpclient.ErrProtocol},
		{"server-error", bearer, 503, mcpclient.ErrUnavailable},
		{"auth", bearer, 401, mcpclient.ErrCredential},
		{"oversized", strings.Repeat(" ", 1<<20) + `{}`, 200, mcpclient.ErrProtocol},
		{"unsafe-result", `{"jsonrpc":"2.0","id":2,"result":{"content":[{"type":"text","text":"fixture-private-token"}]}}`, 200, mcpclient.ErrProtocol},
		{"mismatched-id", `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"ok"}]}}`, 200, mcpclient.ErrProtocol},
		{"ambiguous-result", `{"jsonrpc":"2.0","id":2,"result":{"isError":true,"isError":false,"content":[{"type":"text","text":"ok"}]}}`, 200, mcpclient.ErrProtocol},
		{"incomplete", `{"jsonrpc":"2.0","id":2,"result":{"resultType":"input_required","content":[{"type":"text","text":"ok"}]}}`, 200, mcpclient.ErrProtocol},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			client := modern(t, func(w http.ResponseWriter, q rpcRequest) {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			})
			out, err := client.CallTool(t.Context(), endpoint, bearer, "write", json.RawMessage("{}"))
			if out != "" || !errors.Is(err, tc.want) || strings.Contains(err.Error(), bearer) || calls.Load() != 1 {
				t.Fatal("replayed write or leaked server data", err)
			}
		})
	}
}
