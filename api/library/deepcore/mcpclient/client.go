// Package mcpclient implements outbound Streamable HTTP for approved MCP
// connections. It never uses the process proxy, cookies, or a shared session.
package mcpclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/library/config"
)

var (
	ErrDisabled    = errors.New("MCP is not configured")
	ErrEndpoint    = errors.New("MCP endpoint not permitted")
	ErrCredential  = errors.New("invalid MCP credential")
	ErrProtocol    = errors.New("invalid or unsupported MCP response")
	ErrTool        = errors.New("MCP tool reported failure")
	ErrUnavailable = errors.New("MCP server unavailable")
)

// Network supplies trusted process-level dependencies, never connection
// settings. Even custom dialers receive only a validated, pinned IP address.
type Network struct {
	LookupNetIP func(context.Context, string, string) ([]netip.Addr, error)
	DialContext func(context.Context, string, string) (net.Conn, error)
	RootCAs     *x509.CertPool
}

type Client struct {
	allowed map[string]bool
	network Network
	key     string
}

func New() *Client { return NewWithNetwork(Network{}) }

func NewWithNetwork(network Network) *Client {
	if network.LookupNetIP == nil {
		network.LookupNetIP = net.DefaultResolver.LookupNetIP
	}
	if network.DialContext == nil {
		network.DialContext = (&net.Dialer{Timeout: 5 * time.Second}).DialContext
	}
	c := &Client{network: network, allowed: make(map[string]bool), key: config.GetString("MCP_CREDENTIAL_KEY")}
	for _, name := range strings.Split(config.GetString("MCP_ALLOWED_HOSTS"), ",") {
		if name = strings.ToLower(strings.TrimSpace(name)); validHost(name) {
			c.allowed[name] = true
		}
	}
	return c
}

var hostLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func validHost(host string) bool {
	if len(host) > 253 || !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".home.arpa") {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if !hostLabel.MatchString(label) {
			return false
		}
	}
	// An alphabetic TLD also excludes literal and abbreviated IPv4 addresses.
	return labels[len(labels)-1][0] >= 'a'
}

// ValidateEndpoint checks the static policy without making a network request.
// DNS is checked immediately before use, not when a draft is saved.
func (c *Client) ValidateEndpoint(endpoint string) error {
	if len(endpoint) > 2048 || !utf8.ValidString(endpoint) || strings.ContainsAny(endpoint, "?#\\") {
		return ErrEndpoint
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil ||
		(u.Host != u.Hostname() && u.Host != u.Hostname()+":443") ||
		strings.Contains(u.Path, "\\") || strings.IndexFunc(u.Path, unicode.IsControl) >= 0 {
		return ErrEndpoint
	}
	host := strings.ToLower(u.Hostname())
	if !visibleASCII(u.Hostname(), 253) || !validHost(host) {
		return ErrEndpoint
	}
	if len(c.allowed) == 0 {
		return ErrDisabled
	}
	if !c.allowed[host] {
		return ErrEndpoint
	}
	return nil
}

// IsGlobalUnicast also admits private, documentation, shared carrier, and
// transition ranges. Restrict IPv6 to native global space, excluding tunnels.
var special = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("168.63.129.16/32"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("3fff::/20"),
}

func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" || ip.Is6() && ip.As16()[0]&0xe0 != 0x20 {
		return false
	}
	for _, subnet := range special {
		if subnet.Contains(ip) {
			return false
		}
	}
	return true
}

func (c *Client) connect(ctx context.Context, endpoint, token string) (*session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := c.ValidateEndpoint(endpoint); err != nil {
		return nil, err
	}
	if token != "" && !visibleASCII(token, 4096) {
		return nil, ErrCredential
	}
	u, _ := url.Parse(endpoint)
	host := strings.ToLower(u.Hostname())
	addrs, err := c.network.LookupNetIP(ctx, "ip", host+".")
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || len(addrs) == 0 {
		return nil, ErrUnavailable
	}
	for _, addr := range addrs {
		if !public(addr) {
			return nil, ErrEndpoint
		}
	}
	target := net.JoinHostPort(addrs[0].Unmap().String(), "443")
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return c.network.DialContext(ctx, network, target)
		},
		TLSClientConfig:     &tls.Config{ServerName: host, RootCAs: c.network.RootCAs, MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 5 * time.Second, MaxResponseHeaderBytes: 16 << 10,
		DisableCompression: true, DisableKeepAlives: true,
	}
	return &session{endpoint: endpoint, token: token, client: &http.Client{
		Transport:     tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func visibleASCII(s string, limit int) bool {
	return len(s) > 0 && len(s) <= limit && strings.IndexFunc(s, func(r rune) bool { return r < 0x21 || r > 0x7e }) < 0
}
