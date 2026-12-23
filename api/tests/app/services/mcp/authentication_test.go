package mcp_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	model "github.com/allotroper/floqex/api/app/models/mcp"
	"github.com/allotroper/floqex/api/app/services/mcp"
	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
	"github.com/allotroper/floqex/api/tests/internal/mcpstub"
	"github.com/gin-gonic/gin"
)

func TestMCPAuthentication(t *testing.T) {
	f := setup(t)
	input := gin.H{"name": "Search", "endpoint": endpoint, "auth_mode": "service", "enabled": true, "auth_type": "api_key"}
	f.request("21", "POST", "", input, 422, nil)
	input["token"] = "private-test-api-key"
	for _, name := range []string{"", "Authorization", "Host", "x-test\nkey", "Mcp-Session-Id", "x-forwarded-key"} {
		input["api_key_header"] = name
		f.request("21", "POST", "", input, 422, nil)
	}
	delete(input, "api_key_header")
	for _, v := range []string{"unknown", "", "none"} {
		input["auth_type"] = v
		f.request("21", "POST", "", input, 422, nil)
	}
	input["auth_type"] = "api_key"
	f.request("22", "POST", "", input, 403, nil)
	var c mcp.Connection
	f.request("21", "POST", "", input, 200, &c)
	if c.AuthType != "api_key" || c.APIKeyHeader != "x-api-key" || !c.CredentialConfigured {
		t.Fatal("missing API key settings")
	}
	load := func() model.Connection {
		var row model.Connection
		if err := f.db.Take(&row, "id=?", c.ID).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	saved := load()
	if !strings.HasPrefix(saved.ServiceToken, "v1:") || strings.Contains(saved.ServiceToken, "private-test-") {
		t.Fatal("stored a plaintext key")
	}
	delete(input, "token")
	input["revision"] = c.Revision
	input["api_key_header"] = "X-API-Key"
	input["name"] = "New name"
	f.request("21", "PUT", "/"+c.ID, input, 200, &c)
	if v := load(); v.ServiceToken != saved.ServiceToken || v.Generation != saved.Generation {
		t.Fatal("renaming or changing case discarded the key")
	}
	input["revision"] = c.Revision
	input["api_key_header"] = "x-vendor-token"
	f.request("21", "PUT", "/"+c.ID, input, 422, nil)
	delete(input, "api_key_header")
	input["auth_type"] = "bearer"
	f.request("21", "PUT", "/"+c.ID, input, 422, nil)
	input["auth_type"] = "api_key"
	input["endpoint"] = endpoint + "/other"
	f.request("21", "PUT", "/"+c.ID, input, 422, nil)
	input["endpoint"] = endpoint
	delete(input, "auth_type")
	input["token"] = "private-test-legacy"
	f.request("21", "PUT", "/"+c.ID, input, 422, nil)
	if v := load(); v.ServiceToken != saved.ServiceToken || v.Revision != c.Revision {
		t.Fatal("failed changes mutated saved credentials")
	}
	delete(input, "token")
	input["auth_type"] = "none"
	f.request("21", "PUT", "/"+c.ID, input, 200, &c)
	if v := load(); v.ServiceToken != "" || v.APIKeyHeader != "" || v.Generation != saved.Generation+1 || c.AuthType != "none" || c.CredentialConfigured {
		t.Fatal("failed to revoke API key")
	}
	f.request("21", "POST", "", gin.H{"name": "test", "endpoint": endpoint, "enabled": true, "auth_mode": "personal", "auth_type": "none"}, 422, nil)
}

func TestMCPAPIKeyDispatch(t *testing.T) {
	for _, mode := range []string{"service", "personal"} {
		t.Run(mode, func(t *testing.T) {
			f, admin := systemCatalog(t)
			var requests, calls atomic.Int32
			const key = "private-test-vendor"
			network := mcpstub.Network(t, func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				expect := key
				if mode == "personal" && r.Header.Get("X-Project-ID") == key+"-member" {
					expect += "-member"
				}
				if r.Header.Get("Authorization") != "" || r.Header.Get("X-Project-ID") != expect || r.URL.RawQuery != "" {
					t.Error("incorrect API key transport")
				}
				var q struct {
					ID     int
					Method string
				}
				if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
					t.Error(err)
					return
				}
				var result string
				switch q.Method {
				case "server/discover":
					result = `{"supportedVersions":["2026-07-28"],"capabilities":{"tools":{}}}`
				case "tools/list":
					result = `{"tools":[{"name":"lookup","description":"search","inputSchema":` + schema + `}]}`
				case "tools/call":
					if mode == "personal" && expect != key+"-member" {
						t.Error("member used the administrator's discovery credential")
					}
					calls.Add(1)
					result = `{"content":[{"type":"text","text":"ok"}]}`
				default:
					t.Error("unexpected method")
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":%s}`, q.ID, result)
			})
			admin.ctx = mcp.WithClient(t.Context(), mcpclient.NewWithNetwork(network))
			f.ctx = mcp.WithClient(t.Context(), mcpclient.NewWithNetwork(network))
			input := gin.H{"name": "Search", "auth_mode": mode, "auth_type": "api_key", "api_key_header": "X-Project-ID", "endpoint": "https://example.com/mcp", "enabled": true}
			if mode == "service" {
				input["token"] = key
			}
			var c mcp.Connection
			admin.request("", "POST", "", input, 200, &c)
			if mode == "personal" {
				admin.request("", "PUT", "/"+c.ID+"/credential", gin.H{"revision": c.Revision, "token": key}, 200, &c)
			}
			admin.request("", "POST", "/"+c.ID+"/test", gin.H{"revision": c.Revision}, 200, nil)
			c = admin.review(admin.sync(c), "auto")
			b := binding(c)
			if mode == "personal" {
				if _, err := f.call("21", b, json.RawMessage(arguments)); !errors.Is(err, mcp.ErrCredentialRequired) {
					t.Fatal("member inherited admin credential")
				}
				f.request("21", "PUT", "/"+c.ID+"/credential", gin.H{"revision": c.Revision, "token": key + "-member"}, 200, nil)
			}
			if got, err := f.call("21", b, json.RawMessage(arguments)); err != nil || got != "ok" || calls.Load() != 1 {
				t.Fatal("API key call failed", err)
			}
			before := requests.Load()
			// The encrypted secret must be unusable under another header or as a Bearer token.
			for _, bad := range []string{"x-other-key", "", "Authorization"} {
				f.sql("UPDATE mcp_connections SET api_key_header=? WHERE id=?", bad, c.ID)
				if _, err := f.call("21", b, json.RawMessage(arguments)); !errors.Is(err, mcp.ErrDisabled) || requests.Load() != before {
					t.Fatal("credential was reused under a changed header", err)
				}
			}
			f.sql("UPDATE mcp_connections SET api_key_header='x-project-id' WHERE id=?", c.ID)
			input["revision"] = c.Revision
			input["api_key_header"] = "x-replacement-key"
			if mode == "service" {
				input["token"] = key + "-new"
			}
			admin.request("", "PUT", "/"+c.ID, input, 200, &c)
			var n int64
			if err := f.db.Model(&model.Credential{}).Where("connection_id=?", c.ID).Count(&n).Error; err != nil || n != 0 || len(c.Tools) != 0 {
				t.Fatal("header change retained stale grants or secrets", err)
			}
			if _, err := mcp.Resolve(f.db, "10", "21", b.Latest()); !errors.Is(err, mcp.ErrDenied) {
				t.Fatal("old binding followed a new credential")
			}
		})
	}
}
