// Package mcpclient implements outbound Streamable HTTP for approved MCP
// connections. It never uses the process proxy, cookies, or a shared session.
package mcpclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/library/config"
)

var (
	ErrDisabled       = errors.New("MCP is not configured")
	ErrEndpoint       = errors.New("MCP endpoint not permitted")
	ErrHostNotAllowed = fmt.Errorf("%w: host not on allowlist", ErrEndpoint)
	ErrCredential     = errors.New("invalid MCP credential")
	ErrProtocol       = errors.New("invalid or unsupported MCP response")
	ErrTool           = errors.New("MCP tool reported failure")
	ErrUnavailable    = errors.New("MCP server unavailable")
)

// Network supplies trusted process-level dependencies, never connection
// settings. Even custom dialers receive only a validated, pinned IP address.
type Network struct {
	LookupNetIP func(context.Context, string, string) ([]netip.Addr, error)
	DialContext func(context.Context, string, string) (net.Conn, error)
	RootCAs     *x509.CertPool
}

type Client struct {
	allowed      map[string]bool
	unrestricted bool
	network      Network
	key          string
	apiKeyHeader string
}

func New() *Client { return NewWithNetwork(Network{}) }

func NewWithNetwork(network Network) *Client {
	if network.LookupNetIP == nil {
		network.LookupNetIP = net.DefaultResolver.LookupNetIP
	}
	if network.DialContext == nil {
		network.DialContext = (&net.Dialer{Timeout: 5 * time.Second}).DialContext
	}
	c := &Client{network: network, key: config.GetString("MCP_CREDENTIAL_KEY")}
	return c.WithAllowedHosts(EnvironmentHosts(), false)
}

// EnvironmentHosts returns the effective legacy allowlist before a platform
// administrator has saved a domain policy.
func EnvironmentHosts() []string {
	hosts := []string{}
	for _, name := range strings.Split(config.GetString("MCP_ALLOWED_HOSTS"), ",") {
		name = strings.TrimSpace(name)
		if !visibleASCII(name, 253) {
			continue
		}
		if name = strings.ToLower(name); ValidHost(name) {
			hosts = append(hosts, name)
		}
	}
	slices.Sort(hosts)
	return slices.Compact(hosts)
}

// WithAllowedHosts snapshots a trusted policy for this operation. Only an
// explicit unrestricted policy permits hosts outside the list.
func (c *Client) WithAllowedHosts(hosts []string, unrestricted bool) *Client {
	next := *c
	next.unrestricted = unrestricted
	next.allowed = make(map[string]bool, len(hosts))
	for _, host := range hosts {
		next.allowed[host] = true
	}
	return &next
}

var headerName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*(-[A-Za-z0-9]+)*$`)

// NormalizeAPIKeyHeader accepts provider-defined credential names. The
// transport owns routing, framing, session and other protocol headers.
func NormalizeAPIKeyHeader(header string) (string, error) {
	if len(header) > 64 || !headerName.MatchString(header) {
		return "", ErrCredential
	}
	name := strings.ToLower(header)
	for _, prefix := range []string{
		"accept-", "access-control-", "content-", "if-", "mcp-", "proxy-", "sec-", "websocket-",
		"x-forwarded-", "x-original-", "x-http-", "x-proxy-", "x-real-",
	} {
		if strings.HasPrefix(name, prefix) {
			return "", ErrCredential
		}
	}
	switch name {
	case "accept", "authorization", "cache-control", "connection", "cookie", "cookie2", "date", "expect", "forwarded",
		"from", "host", "http2-settings", "keep-alive", "max-forwards", "origin", "pragma", "range", "referer",
		"te", "trailer", "transfer-encoding", "upgrade", "user-agent", "via", "warning", "www-authenticate",
		"allow", "location", "retry-after", "server", "set-cookie", "vary", "traceparent", "tracestate", "baggage",
		"idempotency-key", "x-idempotency-key", "cache-key", "x-cache-key", "surrogate-key", "lock-token",
		"x-rewrite-url", "x-method-override", "x-host", "x-url-scheme", "x-request-id", "x-correlation-id":
		return "", ErrCredential
	}
	return name, nil
}

// WithAPIKeyHeader sends one custom credential header with no added prefix.
// The encrypted connection settings and wire format keep their original names.
func (c *Client) WithAPIKeyHeader(header string) (*Client, error) {
	name, err := NormalizeAPIKeyHeader(header)
	if err != nil {
		return nil, err
	}
	next := *c
	next.apiKeyHeader = name
	return &next, nil
}

var hostLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// ValidHost checks a lowercase DNS name. Public addresses are verified when dialing.
func ValidHost(host string) bool {
	if len(host) > 253 || !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || host == "home.arpa" || strings.HasSuffix(host, ".home.arpa") {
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
	if !visibleASCII(u.Hostname(), 253) || !ValidHost(host) {
		return ErrEndpoint
	}
	if c.unrestricted {
		return nil
	}
	if len(c.allowed) == 0 {
		return ErrDisabled
	}
	if !c.allowed[host] {
		return ErrHostNotAllowed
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

// PublicAddress is the common address policy for DNS-pinned HTTPS clients.
func PublicAddress(ip netip.Addr) bool {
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
	if (token != "" || c.apiKeyHeader != "") && !visibleASCII(token, 4096) {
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
		if !PublicAddress(addr) {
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
	return &session{endpoint: endpoint, token: token, apiKeyHeader: c.apiKeyHeader, client: &http.Client{
		Transport:     tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func visibleASCII(s string, limit int) bool {
	return len(s) > 0 && len(s) <= limit && strings.IndexFunc(s, func(r rune) bool { return r < 0x21 || r > 0x7e }) < 0
}
