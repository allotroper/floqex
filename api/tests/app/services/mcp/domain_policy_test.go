package mcp_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/allotroper/floqex/api/app/services/mcp"
	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
	"github.com/allotroper/floqex/api/tests/internal/mcpstub"
	"github.com/gin-gonic/gin"
)

func TestMCPDomainPolicy(t *testing.T) {
	f := setup(t)
	t.Setenv("MCP_ALLOWED_HOSTS", "")
	t.Setenv("APPENV_MCP_ALLOWED_HOSTS", "")
	if p, err := mcp.GetDomainPolicy(f.db); err != nil || p.Mode != "disabled" || p.Hosts == nil || len(p.Hosts) != 0 {
		t.Fatal("empty environment must not enable remote access", err)
	}
	for _, hosts := range [][]string{
		nil, {}, {" "}, {"test.example", "*.example"}, {"test.example:443"}, {"127.0.0.1"}, {"host.internal"},
		{"K.example"}, {"test.example/path"}, {"a.example,b.example"}, {strings.Repeat("a", 64) + ".example"}, make([]string, 257),
	} {
		if _, err := mcp.SetDomainPolicy(f.db, 0, "allowlist", hosts); !errors.Is(err, mcp.ErrInvalid) {
			t.Fatal("invalid domain list accepted")
		}
	}
	for _, mode := range []string{"", "environment", "*", "Unrestricted"} {
		if _, err := mcp.SetDomainPolicy(f.db, 0, mode, []string{}); !errors.Is(err, mcp.ErrInvalid) {
			t.Fatal("invalid mode accepted")
		}
	}
	// Competing first saves must not silently overwrite each other.
	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := mcp.SetDomainPolicy(f.db, 0, "allowlist", []string{" TEST.example ", "other.example", "test.example"})
			results <- err
		}()
	}
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, mcp.ErrConflict) || b == nil && errors.Is(a, mcp.ErrConflict)) {
		t.Fatal("expected one version conflict", a, b)
	}
	t.Setenv("APPENV_MCP_ALLOWED_HOSTS", "outside.example")
	p, err := mcp.GetDomainPolicy(f.db)
	if err != nil || p.Source != "database" || p.Revision != 1 || !slices.Equal(p.Hosts, []string{"other.example", "test.example"}) {
		t.Fatal("stored policy not authoritative", err)
	}
	input := gin.H{"name": "Search", "endpoint": "https://outside.example/mcp", "enabled": true, "auth_mode": "service"}
	f.request("21", "POST", "", input, 422, nil)
	// Neither a corrupt policy nor a missing row can restore the environment.
	for _, query := range []string{"UPDATE mcp_domain_policies SET mode='typo'", "DELETE FROM mcp_domain_policies"} {
		f.sql(query)
		f.request("21", "POST", "", input, 503, nil)
	}
}

func TestMCPDomainPolicyDispatch(t *testing.T) {
	f := setup(t)
	var calls, requests atomic.Int32
	var revoke atomic.Bool
	network := mcpstub.Network(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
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
			if revoke.Swap(false) {
				if _, err := mcp.SetDomainPolicy(f.db, 2, "disabled", []string{"example.com"}); err != nil {
					t.Error(err)
				}
			}
			result = `{"tools":[{"name":"lookup","description":"search","inputSchema":` + schema + `}]}`
		case "tools/call":
			calls.Add(1)
			result = `{"content":[{"type":"text","text":"ok"}]}`
		default:
			t.Error("unexpected request")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":%s}`, q.ID, result)
	})
	// Both long-lived processes start with a different environment list.
	t.Setenv("APPENV_MCP_ALLOWED_HOSTS", "outside.example")
	f.ctx = mcp.WithClient(t.Context(), mcpclient.NewWithNetwork(network))
	worker := mcp.WithClient(t.Context(), mcpclient.NewWithNetwork(network))
	input := gin.H{"name": "Search", "endpoint": "https://example.com/mcp", "enabled": true, "auth_mode": "service"}
	f.request("21", "POST", "", input, 422, nil)
	if _, err := mcp.SetDomainPolicy(f.db, 0, "unrestricted", []string{}); err != nil {
		t.Fatal(err)
	}
	var c mcp.Connection
	f.request("21", "POST", "", input, 200, &c)
	c = f.review(f.sync(c), "auto")
	b := binding(c)
	pin, err := mcp.CredentialFingerprint(f.db, "10", "21", b)
	if err != nil {
		t.Fatal(err)
	}
	call := func() error {
		_, err := mcp.CallGuarded(worker, f.db, "10", "21", b, json.RawMessage(arguments), pin, permit)
		return err
	}
	if err := call(); err != nil || calls.Load() != 1 {
		t.Fatal("unrestricted domain not usable", err)
	}
	if _, err := mcp.SetDomainPolicy(f.db, 1, "allowlist", []string{"example.com"}); err != nil {
		t.Fatal(err)
	}
	revoke.Store(true)
	if err := call(); !errors.Is(err, mcp.ErrDisabled) || calls.Load() != 1 {
		t.Fatal("dispatched arguments after revocation during discovery", err)
	}
	before := requests.Load()
	for _, action := range []string{"test", "preview", "sync"} {
		f.request("21", "POST", "/"+c.ID+"/"+action, gin.H{"revision": c.Revision}, 503, nil)
	}
	if err := call(); !errors.Is(err, mcp.ErrDisabled) || requests.Load() != before {
		t.Fatal("disabled policy allowed a network request", err)
	}
	if _, err := mcp.SetDomainPolicy(f.db, 3, "allowlist", []string{"example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := call(); err != nil || calls.Load() != 2 {
		t.Fatal("restored policy not consumed by existing worker", err)
	}
}
