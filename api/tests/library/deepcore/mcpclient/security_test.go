package mcpclient_test

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
	"github.com/allotroper/floqex/api/tests/internal/mcpstub"
)

const endpoint = "https://example.com/mcp"
const bearer = "fixture-private-token"

func allow(t *testing.T, hosts string) {
	t.Helper()
	t.Setenv("APPENV_MCP_ALLOWED_HOSTS", hosts)
	t.Setenv("MCP_ALLOWED_HOSTS", hosts)
}

func network(t *testing.T, h http.HandlerFunc) mcpclient.Network { return mcpstub.Network(t, h) }

func TestMCPClientDomainPolicy(t *testing.T) {
	allow(t, "*,*.example.com,https://example.com,127.0.0.1,local,host.internal")
	if hosts := mcpclient.EnvironmentHosts(); hosts == nil || len(hosts) != 0 {
		t.Fatalf("invalid environment hosts yielded %#v", hosts)
	}
	allow(t, " z.example , EXAMPLE.COM,localhost, example.com, *.example, K.example")
	if got := mcpclient.EnvironmentHosts(); !slices.Equal(got, []string{"example.com", "z.example"}) {
		t.Fatalf("unexpected environment hosts: %q", got)
	}
	for _, host := range []string{"Example.com", "example.com.", ".example.com", "a..com", "host.home.arpa", "home.arpa",
		"host.local", "host.localhost", "127.1", "10.0.0.1", "host.example:443", "host.example/path", "主机.example",
		strings.Repeat("a", 64) + ".example", strings.Repeat("a.", 126) + "aa"} {
		if mcpclient.ValidHost(host) {
			t.Errorf("accepted noncanonical host %q", host)
		}
	}

	const other = "https://api.example.com/mcp"
	base := mcpclient.New()
	open := base.WithAllowedHosts(nil, true)
	hosts := []string{"api.example.com"}
	listed := open.WithAllowedHosts(hosts, false)
	disabled := listed.WithAllowedHosts(nil, false)
	hosts[0] = "example.com"
	if base.ValidateEndpoint(endpoint) != nil || !errors.Is(base.ValidateEndpoint(other), mcpclient.ErrHostNotAllowed) ||
		open.ValidateEndpoint(other) != nil || open.ValidateEndpoint(endpoint) != nil ||
		listed.ValidateEndpoint(other) != nil || !errors.Is(listed.ValidateEndpoint(endpoint), mcpclient.ErrHostNotAllowed) ||
		!errors.Is(disabled.ValidateEndpoint(other), mcpclient.ErrDisabled) {
		t.Fatal("domain policies leaked into each other or inherited stale hosts")
	}
}

func TestMCPEndpointIsolation(t *testing.T) {
	allow(t, "")
	if !errors.Is(mcpclient.New().ValidateEndpoint(endpoint), mcpclient.ErrDisabled) {
		t.Fatal("missing allowlist enabled outbound traffic")
	}
	allow(t, "EXAMPLE.COM, *.example.org,127.0.0.1, metadata.google.internal,localhost,server.local,example.com.evil:8080")
	for _, url := range []string{"https://api.example.com/mcp", "https://api.example.org/mcp"} {
		if !errors.Is(mcpclient.New().ValidateEndpoint(url), mcpclient.ErrHostNotAllowed) {
			t.Errorf("accepted unlisted host %q", url)
		}
	}
	t.Run("allowlist", func(t *testing.T) {
		checkEndpointIsolation(t, mcpclient.NewWithNetwork)
	})
	t.Run("unrestricted", func(t *testing.T) {
		checkEndpointIsolation(t, func(n mcpclient.Network) *mcpclient.Client {
			return mcpclient.NewWithNetwork(n).WithAllowedHosts([]string{"other.example"}, true)
		})
	})
}

func checkEndpointIsolation(t *testing.T, client func(mcpclient.Network) *mcpclient.Client) {
	c := client(mcpclient.Network{})
	for _, bad := range []string{
		"http://example.com/mcp", "https://example.com:444/mcp", "https://example.com:/mcp",
		"https://example.com@host.invalid/mcp", "https://any@example.com/mcp",
		"https://example.com/mcp?token=untrusted", endpoint + "#", endpoint + "%00", endpoint + "%5c",
		"https://example.com./mcp", "https://*.example.org/mcp", "https://example.localhost/mcp",
		"https://127.0.0.1/mcp", "https://[::1]/mcp", "https://server.local/mcp", "https://metadata.google.internal/",
		endpoint + strings.Repeat("x", 2048),
	} {
		if !errors.Is(c.ValidateEndpoint(bad), mcpclient.ErrEndpoint) {
			t.Errorf("accepted %q", bad)
		}
	}
	if err := c.ValidateEndpoint("https://example.com:443/mcp"); err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"0.0.0.0", "127.0.0.1", "169.254.169.254", "168.63.129.16", "100.100.100.200", "10.0.0.1", "172.17.0.1", "192.168.1.2", "192.0.2.1", "198.18.0.3", "224.0.0.1", "240.2.3.4", "::1", "::ffff:127.0.0.1", "64:ff9b::a00:1", "fe80::1", "fd00::1", "2002:a00:1::", "2001:db8::1"} {
		n := mcpclient.Network{
			LookupNetIP: func(context.Context, string, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr(private)}, nil
			},
			DialContext: func(context.Context, string, string) (net.Conn, error) {
				t.Error("dialed a mixed DNS result")
				return nil, io.ErrClosedPipe
			},
		}
		if _, err := client(n).ListTools(t.Context(), endpoint, bearer); !errors.Is(err, mcpclient.ErrEndpoint) {
			t.Errorf("did not reject %s: %v", private, err)
		}
	}
	var hits atomic.Int32
	n := network(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Redirect(w, r, "https://example.com/other", http.StatusTemporaryRedirect)
	})
	if _, err := client(n).ListTools(t.Context(), endpoint, bearer+"\n"); !errors.Is(err, mcpclient.ErrCredential) || hits.Load() != 0 {
		t.Fatal("unsafe bearer reached the network")
	}
	if _, err := client(n).ListTools(t.Context(), endpoint, bearer); err == nil || hits.Load() != 1 {
		t.Fatal("redirect followed")
	}
	n.RootCAs = x509.NewCertPool()
	if _, err := client(n).ListTools(t.Context(), endpoint, bearer); err == nil || hits.Load() != 1 {
		t.Fatal("accepted an untrusted TLS certificate")
	}
}

func TestMCPCredentials(t *testing.T) {
	const binding = "workspace:1/user:2/server:3/https://example.com/mcp"
	for _, bad := range []string{"", "invalid", base64.StdEncoding.EncodeToString(make([]byte, 31))} {
		t.Setenv("APPENV_MCP_CREDENTIAL_KEY", bad)
		t.Setenv("MCP_CREDENTIAL_KEY", bad)
		if _, err := mcpclient.New().Seal(bearer, binding); !errors.Is(err, mcpclient.ErrDisabled) {
			t.Fatal("missing or invalid key permitted")
		}
	}
	t.Setenv("APPENV_MCP_CREDENTIAL_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 32))))
	c := mcpclient.New()
	sealed, err := c.Seal(bearer, binding)
	if err != nil || sealed == "" || strings.Contains(sealed, bearer) {
		t.Fatal("credential not sealed")
	}
	second, err := c.Seal(bearer, binding)
	if err != nil || sealed == second {
		t.Fatal("nonce reused")
	}
	if plain, err := c.Open(sealed, binding); err != nil || plain != bearer {
		t.Fatal("credential not readable")
	}
	for _, bad := range []string{"", binding + "/other", strings.Replace(binding, "user:2", "user:3", 1)} {
		if plain, err := c.Open(sealed, bad); !errors.Is(err, mcpclient.ErrCredential) || plain != "" {
			t.Fatal("credential rebound")
		}
	}
	for _, bad := range []string{"", "v1:", sealed[1:], sealed[:len(sealed)-2] + "=="} {
		if _, err := c.Open(bad, binding); !errors.Is(err, mcpclient.ErrCredential) {
			t.Fatal("tampered ciphertext accepted")
		}
	}
	for _, bad := range []string{"", bearer + "\r\nHeader: unsafe", strings.Repeat("x", 4097)} {
		if _, err := c.Seal(bad, binding); !errors.Is(err, mcpclient.ErrCredential) {
			t.Fatal("unsafe bearer accepted")
		}
	}
	t.Setenv("APPENV_MCP_CREDENTIAL_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("y", 32))))
	if plain, err := c.WithAllowedHosts(nil, true).Open(sealed, binding); err != nil || plain != bearer {
		t.Fatal("applying a domain policy changed the client credential key")
	}
	if _, err := mcpclient.New().Open(sealed, binding); !errors.Is(err, mcpclient.ErrCredential) {
		t.Fatal("wrong key accepted")
	}
}
