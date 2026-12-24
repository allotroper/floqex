package attachments

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
)

var downloads = make(chan struct{}, 4)

func validURL(raw string) bool {
	if len(raw) > 8192 || strings.ContainsAny(raw, "#\\") || strings.IndexFunc(raw, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil && u.Opaque == "" &&
		(u.Host == u.Hostname() || u.Host == u.Hostname()+":443") && mcpclient.ValidHost(strings.ToLower(u.Hostname()))
}

func download(ctx context.Context, raw string, remaining int64) ([]byte, string, error) {
	if !validURL(raw) {
		return nil, "", ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	select {
	case downloads <- struct{}{}:
		defer func() { <-downloads }()
	case <-ctx.Done():
		return nil, "", ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, "", ErrInvalid
	}
	network := resources(ctx).Network
	if network.LookupNetIP == nil {
		network.LookupNetIP = net.DefaultResolver.LookupNetIP
	}
	if network.DialContext == nil {
		network.DialContext = (&net.Dialer{Timeout: 4 * time.Second}).DialContext
	}
	host := strings.ToLower(req.URL.Hostname())
	ips, err := network.LookupNetIP(ctx, "ip", host+".")
	if err != nil || len(ips) == 0 {
		return nil, "", ErrUnavailable
	}
	for _, ip := range ips {
		if !mcpclient.PublicAddress(ip) {
			return nil, "", ErrInvalid
		}
	}
	// A fresh transport never uses an environment proxy or repeats DNS resolution.
	// A single RoundTrip cannot forward signed queries through a redirect.
	target := net.JoinHostPort(ips[0].Unmap().String(), "443")
	tr := &http.Transport{
		DialContext: func(ctx context.Context, proto, _ string) (net.Conn, error) {
			return network.DialContext(ctx, proto, target)
		},
		TLSClientConfig:     &tls.Config{ServerName: host, RootCAs: network.RootCAs, MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 5 * time.Second, DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 16 << 10,
	}
	req.Header.Set("Accept", "image/png,image/jpeg,image/webp")
	res, err := tr.RoundTrip(req)
	if err != nil {
		return nil, "", ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Encoding") != "" {
		return nil, "", ErrInvalid
	}
	limit := min(remaining, int64(MaxBytes))
	if res.ContentLength > limit {
		return nil, "", ErrTooLarge
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if int64(len(body)) > limit {
		return nil, "", ErrTooLarge
	}
	if err != nil {
		return nil, "", ErrUnavailable
	}
	return body, res.Header.Get("Content-Type"), nil
}
