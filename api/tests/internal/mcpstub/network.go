package mcpstub

import (
	"context"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
)

// Use a real TLS connection to an isolated listener. The test dialer must
// only receive a numeric public address after the policy checks succeed.
func Network(t *testing.T, h http.HandlerFunc) mcpclient.Network {
	t.Helper()
	t.Setenv("APPENV_MCP_ALLOWED_HOSTS", "example.com")
	t.Setenv("MCP_ALLOWED_HOSTS", "example.com")
	server := httptest.NewTLSServer(h)
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	return mcpclient.Network{
		RootCAs: roots,
		LookupNetIP: func(ctx context.Context, network, host string) ([]netip.Addr, error) {
			if network != "ip" || host != "example.com." {
				t.Error("unexpected DNS lookup")
			}
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != "93.184.216.34:443" {
				t.Error("unvalidated or unresolved dial target")
				return nil, io.ErrClosedPipe
			}
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		},
	}
}
