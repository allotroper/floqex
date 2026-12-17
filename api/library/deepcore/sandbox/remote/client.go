package remote

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/allotroper/floqex/api/library/deepcore/sandbox"
)

type client struct {
	url  string
	http *http.Client
}

// NewClient accepts an HTTPS origin only. Each request authenticates both
// endpoints with a fresh TLS connection, without proxies or redirects.
func NewClient(endpoint, caFile, certFile, keyFile string) (sandbox.Runner, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawPath != "" || u.RawQuery != "" ||
		u.ForceQuery || strings.Contains(endpoint, "#") {
		return nil, sandbox.ErrUnavailable
	}
	roots, pair, err := credentials(caFile, certFile, keyFile)
	if err != nil {
		return nil, err
	}
	u.Path = runPath
	return &client{url: u.String(), http: &http.Client{
		Transport: &http.Transport{
			DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS13, MaxVersion: tls.VersionTLS13,
				RootCAs: roots, Certificates: []tls.Certificate{pair},
			},
			TLSHandshakeTimeout: 5 * time.Second,
			DisableKeepAlives:   true, DisableCompression: true, MaxResponseHeaderBytes: 16 << 10,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (c *client) Run(ctx context.Context, q sandbox.Request) (sandbox.Result, error) {
	if err := ctx.Err(); err != nil {
		return sandbox.Result{}, err
	}
	q, err := q.Validated()
	if err != nil {
		return sandbox.Result{}, err
	}
	data, err := encode(q)
	if err != nil || len(data) > requestLimit {
		return sandbox.Result{}, sandbox.ErrInvalidRequest
	}
	// Reserve time for a canceled invocation to finish forced cleanup.
	ctx, cancel := context.WithTimeout(ctx, q.Timeout+10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(data))
	if err != nil {
		return sandbox.Result{}, sandbox.ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return sandbox.Result{}, ctx.Err()
		}
		return sandbox.Result{}, sandbox.ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return sandbox.Result{}, errorFor(resp.StatusCode)
	}
	if resp.Header.Get("Content-Type") != "application/json" || resp.Header.Get("Content-Encoding") != "" {
		return sandbox.Result{}, sandbox.ErrUnavailable
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, responseLimit+1))
	if ctx.Err() != nil {
		return sandbox.Result{}, ctx.Err()
	}
	if len(body) > responseLimit {
		return sandbox.Result{}, sandbox.ErrOutputLimit
	}
	var result sandbox.Result
	if err != nil || !decode(body, &result) || len(result.ResultJSON) == 0 {
		return sandbox.Result{}, sandbox.ErrUnavailable
	}
	return result, nil
}
