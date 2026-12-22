package mcp_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/jwt"
	"github.com/allotroper/floqex/api/routes"
	"github.com/gin-gonic/gin"
)

func TestMCPDomainPolicyHTTP(t *testing.T) {
	const path = "/admin/v1/mcp/domain-policy"
	_, a := systemCatalog(t)
	a.sql("INSERT INTO workspaces(id,name,type) VALUES(10,'team','custom')")
	// Exercise the real route groups, including the outer request size limit.
	a.r = gin.New()
	routes.RegisterAPIRoutes(a.r)

	zone := app.Timezone
	app.Timezone = time.UTC
	t.Cleanup(func() { app.Timezone = zone })
	t.Setenv("app.key", rand.Text())
	t.Setenv("jwt.expire_time", "10")
	owner := jwt.NewJWT().IssueToken("21", "owner", 0)
	if owner == "" {
		t.Fatal("missing workspace session")
	}
	open := gin.H{"mode": "unrestricted", "revision": 0, "hosts": []string{}}
	for _, method := range []string{"GET", "PUT"} {
		a.requestAt("", owner, method, path, open, 401, nil)
		for alternate, token := range map[string]string{
			"/v1/workspace/10/mcp/domain-policy":        owner,
			"/admin/v1/workspaces/10/mcp/domain-policy": a.adminToken,
		} {
			req := httptest.NewRequest(method, alternate, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			a.r.ServeHTTP(w, req)
			if w.Code != 404 {
				t.Fatalf("unexpected policy route %s %s", method, alternate)
			}
		}
	}
	type policy struct {
		Mode, Source string
		Hosts        []string
		Revision     int64
	}
	read := func() policy {
		t.Helper()
		var p policy
		a.requestAt("", a.adminToken, "GET", path, nil, 200, &p)
		return p
	}
	write := func(body any, status int) policy {
		t.Helper()
		var p policy
		if status == 200 {
			a.requestAt("", a.adminToken, "PUT", path, body, status, &p)
		} else {
			a.requestAt("", a.adminToken, "PUT", path, body, status, nil)
		}
		return p
	}
	if p := read(); p.Mode != "allowlist" || p.Source != "environment" || p.Revision != 0 || !slices.Equal(p.Hosts, []string{"test.example"}) {
		t.Fatal("wrong initial domain policy")
	}
	for _, invalid := range []any{
		gin.H{"mode": "unrestricted", "hosts": []string{}},
		gin.H{"mode": "unrestricted", "hosts": []string{}, "revision": nil},
		gin.H{"mode": "unrestricted", "hosts": []string{}, "revision": "0"},
		gin.H{"mode": "unrestricted", "revision": 0},
		gin.H{"mode": "unrestricted", "revision": 0, "hosts": nil},
		gin.H{"mode": "unrestricted", "revision": 0, "hosts": []any{nil}},
		gin.H{"mode": "unrestricted", "revision": 0, "hosts": "test.example"},
		gin.H{"mode": "unrestricted", "revision": 0, "hosts": []string{}, "workspace_id": "10"},
		gin.H{"revision": 0, "hosts": []string{}},
		gin.H{"mode": nil, "revision": 0, "hosts": []string{}},
		gin.H{"mode": "allowlist", "revision": 0, "hosts": []string{}},
		gin.H{"mode": "allowlist", "revision": 0, "hosts": []string{"https://private-test-secret.example"}},
		json.RawMessage(`{"mode":"disabled","mode":"unrestricted","revision":0,"hosts":[]}`),
	} {
		write(invalid, 422)
	}
	for _, suffix := range []string{"{}", strings.Repeat(" ", 80<<10)} {
		req := httptest.NewRequest("PUT", path, strings.NewReader(`{"mode":"unrestricted","revision":0,"hosts":[]}`+suffix))
		req.Header.Set("Authorization", "Bearer "+a.adminToken)
		w := httptest.NewRecorder()
		a.r.ServeHTTP(w, req)
		if w.Code != 422 {
			t.Fatal("accepted trailing or oversized request")
		}
	}
	if p := read(); p.Revision != 0 || p.Source != "environment" {
		t.Fatal("invalid write changed the domain policy")
	}
	// The longest valid list exceeds the default 64 KiB admin limit.
	hosts := make([]string, 256)
	suffix := strings.Repeat("a", 60) + strings.Repeat("."+strings.Repeat("b", 63), 2) + "." + strings.Repeat("c", 61)
	for i := range hosts {
		hosts[i] = fmt.Sprintf("%03d", i) + suffix
	}
	write(gin.H{"mode": "allowlist", "hosts": append(hosts, "extra.example"), "revision": 0}, 422)
	p := write(gin.H{"mode": "allowlist", "hosts": hosts, "revision": 0}, 200)
	if p.Mode != "allowlist" || p.Source != "database" || p.Revision != 1 || !slices.Equal(p.Hosts, hosts) {
		t.Fatal("incomplete allowlist response")
	}
	write(open, 409)
	if p = read(); p.Mode != "allowlist" || p.Revision != 1 || !slices.Equal(p.Hosts, hosts) {
		t.Fatal("stale update overwrote the saved allowlist")
	}
	open["revision"] = 1
	write(open, 200)
	if p = read(); p.Mode != "unrestricted" || p.Source != "database" || p.Revision != 2 || p.Hosts == nil || len(p.Hosts) != 0 {
		t.Fatal("explicit unrestricted mode was not persisted")
	}
	write(gin.H{"revision": 2, "mode": "disabled", "hosts": []string{}}, 200)
	if p = read(); p.Mode != "disabled" || p.Revision != 3 || p.Hosts == nil || len(p.Hosts) != 0 {
		t.Fatal("disabled mode did not override the environment")
	}
	a.sql("CREATE TRIGGER reject_policy BEFORE UPDATE ON mcp_domain_policies BEGIN SELECT RAISE(ABORT,'private-test-storage'); END")
	open["revision"] = 3
	write(open, 500)
	if p = read(); p.Mode != "disabled" || p.Revision != 3 {
		t.Fatal("failed write changed the domain policy")
	}
	a.sql("ALTER TABLE mcp_domain_policies RENAME TO offline_policies")
	if msg := a.requestAt("", a.adminToken, "GET", path, nil, 500, nil); strings.Contains(msg, "mcp_domain_policies") {
		t.Fatal("storage error leaked into policy response")
	}
}
