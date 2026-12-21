package site_test

import (
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/library/site"
)

func TestServerAddress(t *testing.T) {
	var s site.Settings
	for _, tc := range []struct{ raw, prefix, origin, path, base string }{
		{" HTTPS://API.example.com:8443/ ", " /gw/api/ ", "https://api.example.com:8443", "/gw/api", "https://api.example.com:8443/gw/api/v1/external"},
		{"http://localhost:3000", "/", "http://localhost:3000", "/", "http://localhost:3000/v1/external"},
		{"https://[2001:db8::1]:9443", "/gw_1/api.v2/~internal-a", "https://[2001:db8::1]:9443", "/gw_1/api.v2/~internal-a", "https://[2001:db8::1]:9443/gw_1/api.v2/~internal-a/v1/external"},
		{"http://127.0.0.1:80", "/api", "http://127.0.0.1", "/api", "http://127.0.0.1/api/v1/external"},
		{"https://APP:443", "/api", "https://app", "/api", "https://app/api/v1/external"},
		{"  ", "/custom", "", "/api", ""},
		{"", "", "", "/api", ""},
	} {
		if err := s.SetServer(tc.raw, tc.prefix); err != nil {
			t.Fatalf("failed to accept %q, %q: %v", tc.raw, tc.prefix, err)
		}
		if s.ServerURL != tc.origin || s.APIPrefix != tc.path || s.ExternalAPIBaseURL() != tc.base {
			t.Fatalf("unexpected normalized server %q %q %q", s.ServerURL, s.APIPrefix, s.ExternalAPIBaseURL())
		}
	}

	previous := site.Settings{ServerURL: "https://example.com", APIPrefix: "/api"}
	for _, origin := range []string{
		"//example.com", "example.com", "ftp://example.com", "https:example.com", "http://", "https://:443",
		"https://example.com:0", "https://example.com:65536", "https://example.com:", "https://example.com:test",
		"https://example.com?q=1", "https://example.com?", "https://example.com#", "https://example.com/#fragment",
		"https://example.com/%2f", "https://example.com//", "https://example.com/api", "https://user@example.com",
		"https://example.com\\", "https://examp le.net", "https://bad..name", "https://-bad.net", "https://bad-.net",
		"https://example.com$", "https://api'host", "https://api_1.net", "https://api\nhost",
		"http://999.0.0.1", "http://127.1", "http://0x7f000001", "http://[not-ipv6]", "http://[127.0.0.1]",
		"http://::1", "http://[fe80::1%25eth0]", "https://" + strings.Repeat("a", 64) + ".com",
	} {
		s = previous
		if err := s.SetServer(origin, "/new"); err == nil || s != previous {
			t.Fatalf("accepted invalid origin or changed settings for %q", origin)
		}
	}
	for _, prefix := range []string{
		"", "api", "//", "//host", "/../api", "/.", "/a/./b", "/a/..", "/a//b", "/api//",
		"/api?q", "/api#", "/a\\b", "/a b", "/%2e", "/api$()", "/a'b", "/a;b", "/a\nb", "/" + strings.Repeat("a", 2048),
	} {
		s = previous
		if err := s.SetServer("https://new.example.com", prefix); err == nil || s != previous {
			t.Fatalf("accepted invalid prefix or changed settings for %q", prefix)
		}
	}
	if base := (site.Settings{ServerURL: "https://example.com", APIPrefix: "/$host"}).ExternalAPIBaseURL(); base != "" {
		t.Fatal("unsafe stored prefix included in request examples")
	}
}
