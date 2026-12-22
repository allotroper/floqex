package mcp_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	controller "github.com/allotroper/floqex/api/app/http/controllers/api/v1/mcp"
	model "github.com/allotroper/floqex/api/app/models/mcp"
	"github.com/allotroper/floqex/api/app/services/mcp"
	"github.com/allotroper/floqex/api/database/migrations"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
	"github.com/allotroper/floqex/api/library/migrate"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	endpoint  = "https://test.example/mcp"
	arguments = `{"q":"hello"}`
	schema    = `{"type":"object","properties":{"q":{"type":"string"}},"required":["q"],"additionalProperties":false}`
)

// Network methods are replaced. Validation, sealing and opening use the
// production client with an ephemeral key and a synthetic allowlisted host.
type server struct {
	*mcpclient.Client
	tools        []mcpclient.Tool
	listErr      error
	onList       func()
	calls, lists int
	token        string
}

func (s *server) ListTools(_ context.Context, _ string, token string) ([]mcpclient.Tool, error) {
	s.lists++
	s.token = token
	if s.onList != nil {
		s.onList()
	}
	return s.tools, s.listErr
}

func (s *server) CallTool(_ context.Context, _ string, token, name string, args json.RawMessage) (string, error) {
	s.calls++
	s.token = token
	if name != "lookup" || string(args) != arguments {
		return "", errors.New("unexpected invocation")
	}
	return "ok", nil
}

type fixture struct {
	t              *testing.T
	db             *gorm.DB
	ctx            context.Context
	s              *server
	r              *gin.Engine
	adminToken     string
	adminWorkspace string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APPENV_MCP_CREDENTIAL_KEY", base64.StdEncoding.EncodeToString(key))
	t.Setenv("APPENV_MCP_ALLOWED_HOSTS", "test.example")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	prev, node := database.DB, snowflake.Node
	database.DB = db
	snowflake.InitSnowflakeNode()
	t.Cleanup(func() { conn.Close(); database.DB = prev; snowflake.Node = node })
	migrations.Initialize()
	m := migrate.Migrator{Folder: "../../../../database/migrations", DB: db, Migrator: db.Migrator()}
	for range 2 {
		if err = m.Up(); err != nil {
			t.Fatal(err)
		}
	}
	s := &server{Client: mcpclient.New(), tools: []mcpclient.Tool{{Name: "lookup", Description: "search", InputSchema: json.RawMessage(schema)}}}
	f := &fixture{t: t, db: db, s: s, ctx: mcp.WithClient(context.Background(), s), r: gin.New()}
	f.sql("INSERT INTO users(id,name) VALUES(21,'owner'),(22,'member'),(23,'other'),(24,'manager')")
	f.sql("INSERT INTO workspace_has_users(id,workspace_id,user_id,role) VALUES(1,10,21,'owner'),(2,10,22,'member'),(3,11,23,'owner'),(4,10,24,'manager')")
	f.r.Use(func(c *gin.Context) { c.Set("current_user_id", c.GetHeader("Test-User")) })
	controller.Register(f.r.Group("/v1/workspace/:workspace_id"))
	return f
}

func (f *fixture) sql(q string, args ...any) {
	f.t.Helper()
	if err := f.db.Exec(q, args...).Error; err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) request(user, method, path string, body any, status int, dst any) string {
	f.t.Helper()
	if f.adminToken != "" {
		base := "/admin/v1"
		if f.adminWorkspace != "" {
			base += "/workspaces/" + f.adminWorkspace
		}
		return f.requestAt("", f.adminToken, method, base+"/mcp/connections"+path, body, status, dst)
	}
	return f.requestAt(user, "", method, "/v1/workspace/10/mcp/connections"+path, body, status, dst)
}

func (f *fixture) requestAt(user, token, method, path string, body any, status int, dst any) string {
	f.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		f.t.Fatal(err)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(raw)).WithContext(f.ctx)
	r.Header.Set("Test-User", user)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.r.ServeHTTP(w, r)
	if strings.Contains(w.Body.String(), "private-test-") || strings.Contains(w.Body.String(), "v1:") {
		f.t.Fatal("credential in HTTP response")
	}
	var env struct {
		Status  int
		Message string
		Data    json.RawMessage
	}
	if w.Code != status || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &env) != nil || (env.Status == 0) != (status == 200) {
		f.t.Fatalf("%s %s returned %d: %s", method, path, w.Code, w.Body.String())
	}
	if dst != nil {
		if err = json.Unmarshal(env.Data, dst); err != nil {
			f.t.Fatal(err)
		}
	}
	return env.Message
}

func (f *fixture) create(mode string) mcp.Connection {
	f.t.Helper()
	input := map[string]any{"name": "Search", "endpoint": endpoint, "auth_mode": mode, "enabled": true}
	if mode == "service" {
		input["token"] = "private-test-team"
	}
	var c mcp.Connection
	f.request("21", "POST", "", input, 200, &c)
	if c.Revision != 1 || len(c.Tools) != 0 || !c.Enabled || c.ID == "" {
		f.t.Fatal("unexpected new connection")
	}
	return c
}

func (f *fixture) preview(c mcp.Connection) mcp.Preview {
	f.t.Helper()
	var p mcp.Preview
	f.request("21", "POST", "/"+c.ID+"/preview", gin.H{"revision": c.Revision}, 200, &p)
	if len(p.PreviewID) != 64 {
		f.t.Fatal("empty preview id")
	}
	return p
}

func (f *fixture) sync(c mcp.Connection) mcp.Connection {
	f.t.Helper()
	var next mcp.Connection
	p := f.preview(c)
	f.request("21", "POST", "/"+c.ID+"/sync", gin.H{"revision": c.Revision, "preview_id": p.PreviewID}, 200, &next)
	if next.Revision != c.Revision+1 {
		f.t.Fatal("sync revision")
	}
	return next
}

func (f *fixture) review(c mcp.Connection, policy string) mcp.Connection {
	f.t.Helper()
	var next mcp.Connection
	f.request("24", "PUT", "/"+c.ID+"/tools/"+c.Tools[0].ID, gin.H{"revision": c.Revision, "effect": "read", "policy": policy, "enabled": true}, 200, &next)
	if next.Revision != c.Revision+1 || !next.Tools[0].Enabled || next.Tools[0].Policy != policy {
		f.t.Fatal("review not applied")
	}
	return next
}

func binding(c mcp.Connection) mcp.Binding {
	return mcp.Binding{ConnectionID: c.ID, ToolID: c.Tools[0].ID, ToolVersionID: c.Tools[0].VersionID}
}

func permit() error { return nil }

func (f *fixture) call(user string, b mcp.Binding, args json.RawMessage) (string, error) {
	pin, err := mcp.CredentialFingerprint(f.db, "10", user, b)
	if err != nil {
		return "", err
	}
	return mcp.CallGuarded(f.ctx, f.db, "10", user, b, args, pin, permit)
}

func TestMCPKeylessConnection(t *testing.T) {
	f := setup(t)
	t.Setenv("MCP_CREDENTIAL_KEY", "")
	t.Setenv("APPENV_MCP_CREDENTIAL_KEY", "")
	allow := func(hosts string) {
		t.Setenv("MCP_ALLOWED_HOSTS", hosts)
		t.Setenv("APPENV_MCP_ALLOWED_HOSTS", hosts)
		f.s.Client = mcpclient.New()
	}
	input := gin.H{"name": "Search", "endpoint": endpoint, "auth_mode": "service", "enabled": true}
	allow("")
	empty := f.request("21", "POST", "", input, 503, nil)
	allow("other.example")
	denied := f.request("21", "POST", "", input, 422, nil)
	if !strings.Contains(empty, "域名访问") || !strings.Contains(denied, "白名单") ||
		empty == denied || strings.Contains(denied, "other.example") {
		t.Fatalf("unclear or unsafe allowlist errors: %q / %q", empty, denied)
	}
	allow("other.example,test.example")
	input["token"] = "private-test-team"
	if msg := f.request("21", "POST", "", input, 503, nil); !strings.Contains(msg, "凭据") || strings.Contains(msg, "域名访问") {
		t.Fatalf("unexpected credential error: %q", msg)
	}
	var catalog mcp.Catalog
	f.request("21", "GET", "", nil, 200, &catalog)
	if len(catalog.Connections) != 0 || f.s.lists != 0 {
		t.Fatal("failed saves persisted a connection or contacted the server")
	}
	delete(input, "token")
	var c mcp.Connection
	f.request("21", "POST", "", input, 200, &c)
	c = f.sync(c)
	if c.CredentialConfigured || f.s.token != "" || len(c.Tools) != 1 || c.Tools[0].Enabled || c.Tools[0].Policy != "deny" {
		t.Fatal("keyless discovery sent credentials or authorized a tool")
	}
}

func TestMCPCatalogLifecycle(t *testing.T) {
	f := setup(t)
	c := f.create("service")
	var stored model.Connection
	if err := f.db.Take(&stored).Error; err != nil || !c.CredentialConfigured || !strings.HasPrefix(stored.ServiceToken, "v1:") || strings.Contains(stored.ServiceToken, "private-test-") {
		t.Fatal("service credential not encrypted")
	}
	var test struct {
		Count int `json:"tool_count"`
	}
	f.request("21", "POST", "/"+c.ID+"/test", gin.H{"revision": 1}, 200, &test)
	if test.Count != 1 || f.s.token != "private-test-team" {
		t.Fatal("service authorization")
	}
	c = f.sync(c)
	if len(c.Tools) != 1 || c.Tools[0].Enabled || c.Tools[0].Policy != "deny" || c.Tools[0].Effect != "write" {
		t.Fatal("discovery auto-authorized a tool")
	}
	if _, err := mcp.Resolve(f.db, "10", "22", binding(c)); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("unreviewed tool resolved")
	}
	c = f.review(c, "confirm")
	b := binding(c)
	latest := mcp.Binding{ConnectionID: c.ID, ToolID: b.ToolID, FollowLatest: true}
	v, err := mcp.Resolve(f.db, "10", "22", latest)
	if err != nil || v.Binding != b || v.Name != "lookup" || v.Policy != "confirm" {
		t.Fatalf("resolve: %+v %v", v, err)
	}
	if _, err = f.call("22", latest, json.RawMessage(arguments)); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("executed unpinned tool")
	}
	for _, args := range []string{`{}`, `{"q":123}`, `{"q":"x","command":"shell"}`, `{"q":"x","q":"y"}`} {
		if _, err = f.call("22", b, json.RawMessage(args)); !errors.Is(err, mcp.ErrInvalid) {
			t.Fatal("invalid arguments reached server")
		}
	}
	pin, err := mcp.CredentialFingerprint(f.db, "10", "22", b)
	if err != nil {
		t.Fatal(err)
	}
	denied := errors.New("lease lost")
	if _, err = mcp.CallGuarded(f.ctx, f.db, "10", "22", b, json.RawMessage(arguments), pin, nil); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("unguarded call")
	}
	before := f.s.lists
	if _, err = mcp.CallGuarded(f.ctx, f.db, "10", "22", b, json.RawMessage(arguments), pin, func() error {
		if f.s.lists != before+1 || f.s.calls != 0 {
			t.Fatal("guard is not between discovery and dispatch")
		}
		return denied
	}); err != denied || f.s.calls != 0 {
		t.Fatal("guard denial lost or executed")
	}
	out, err := f.call("22", b, json.RawMessage(arguments))
	if err != nil || out != "ok" || f.s.calls != 1 || f.s.token != "private-test-team" {
		t.Fatalf("call: %v", err)
	}
	c = f.sync(c)
	if b != binding(c) {
		t.Fatal("unchanged tool lost review")
	}
	f.s.tools[0].InputSchema = json.RawMessage(`{ "properties":{"q":{"type":"string"}},"type":"object","required":["q"],"additionalProperties":false}`)
	if p := f.preview(c); p.Unchanged != 1 {
		t.Fatal("equivalent schema changed grant")
	}
	f.s.tools[0].Description = "changed"
	c = f.sync(c)
	if c.Tools[0].VersionID == b.ToolVersionID || c.Tools[0].Enabled || c.Tools[0].Policy != "deny" {
		t.Fatal("changed tool inherited review")
	}
	c = f.review(c, "admin")
	if _, err = mcp.Resolve(f.db, "10", "22", b); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("obsolete binding resolved")
	}
	f.s.tools = nil
	c = f.sync(c)
	if len(c.Tools) != 0 {
		t.Fatal("missing tool still listed")
	}
	f.s.tools = []mcpclient.Tool{{Name: "lookup", Description: "changed", InputSchema: json.RawMessage(schema)}}
	c = f.sync(c)
	if c.Tools[0].Enabled {
		t.Fatal("reappearing tool inherited grant")
	}
}

func TestMCPPersonalCredentials(t *testing.T) {
	f := setup(t)
	c := f.create("personal")
	path := "/" + c.ID + "/credential"
	credential := func(user, token string) {
		f.request(user, "PUT", path, gin.H{"token": token, "revision": c.Revision}, 200, &c)
		if c.CredentialConfigured != (token != "") {
			t.Fatal("personal status")
		}
	}
	f.request("21", "POST", "/"+c.ID+"/preview", gin.H{"revision": 1}, 422, nil)
	credential("21", "private-test-owner")
	c = f.review(f.sync(c), "auto")
	b := binding(c)
	if _, err := mcp.Resolve(f.db, "10", "22", b); err != nil {
		t.Fatalf("publisher requires credential: %v", err)
	}
	if err := mcp.CheckCredential(f.db, "10", "22", b); !errors.Is(err, mcp.ErrCredentialRequired) {
		t.Fatalf("used manager credential: %v", err)
	}
	var list mcp.Catalog
	f.request("22", "GET", "", nil, 200, &list)
	if list.CanManage || list.Connections[0].CredentialConfigured {
		t.Fatal("leaked credential status")
	}
	credential("22", "private-test-member")
	f.request("22", "POST", "/"+c.ID+"/test", gin.H{"revision": c.Revision}, 200, nil)
	if f.s.token != "private-test-member" {
		t.Fatal("wrong user test")
	}
	pin, err := mcp.CredentialFingerprint(f.db, "10", "22", b)
	if err != nil || len(pin) != 64 {
		t.Fatal("credential pin")
	}
	if _, err = mcp.CallGuarded(f.ctx, f.db, "10", "22", b, json.RawMessage(arguments), pin, permit); err != nil || f.s.token != "private-test-member" {
		t.Fatal("wrong user call")
	}
	live := f.s.tools
	for _, identityTools := range [][]mcpclient.Tool{nil, {{Name: "lookup", Description: "different", InputSchema: json.RawMessage(schema)}}, {{Name: "lookup", Description: "search", InputSchema: json.RawMessage(`{"type":"object"}`)}}} {
		f.s.tools = identityTools
		lists := f.s.lists
		if _, err = mcp.CallGuarded(f.ctx, f.db, "10", "22", b, json.RawMessage(arguments), pin, permit); !errors.Is(err, mcp.ErrDenied) || f.s.lists != lists+1 || f.s.token != "private-test-member" || f.s.calls != 1 {
			t.Fatal("arguments sent for missing or changed tool")
		}
	}
	f.s.tools = live
	f.s.listErr = errors.New("no directory")
	if _, err = mcp.CallGuarded(f.ctx, f.db, "10", "22", b, json.RawMessage(arguments), pin, permit); !errors.Is(err, mcp.ErrUnavailable) || f.s.calls != 1 {
		t.Fatal("arguments sent after discovery failure")
	}
	f.s.listErr = nil
	f.s.onList = func() { credential("22", "private-test-replaced") }
	if _, err = mcp.CallGuarded(f.ctx, f.db, "10", "22", b, json.RawMessage(arguments), pin, permit); !errors.Is(err, mcp.ErrDenied) || f.s.calls != 1 {
		t.Fatal("credentials not rechecked after discovery")
	}
	f.s.onList = nil
	if _, err = mcp.CallGuarded(f.ctx, f.db, "10", "22", b, json.RawMessage(arguments), pin, permit); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("approval survived identity change")
	}
	f.sql("UPDATE mcp_credentials SET token=(SELECT token FROM mcp_credentials WHERE user_id=21) WHERE user_id=22")
	if _, err = f.call("22", b, json.RawMessage(arguments)); !errors.Is(err, mcp.ErrDisabled) {
		t.Fatal("transplanted token accepted")
	}
	credential("22", "")
	if _, err = f.call("22", b, json.RawMessage(arguments)); !errors.Is(err, mcp.ErrCredentialRequired) || f.s.calls != 1 {
		t.Fatal("clearing personal token fell back to service")
	}
	if _, err = f.call("21", b, json.RawMessage(arguments)); err != nil || f.s.token != "private-test-owner" {
		t.Fatal("owner credential affected")
	}
}

func TestMCPSyncAtomicity(t *testing.T) {
	f := setup(t)
	c := f.review(f.sync(f.create("service")), "admin")
	path := "/" + c.ID + "/sync"
	first := f.preview(c)
	if first.Unchanged != 1 {
		t.Fatal("no-op sync would replace tool")
	}
	f.request("21", "POST", path, gin.H{"revision": c.Revision}, 409, nil)
	f.s.listErr = errors.New("private-test-upstream")
	f.request("21", "POST", path, gin.H{"revision": c.Revision, "preview_id": first.PreviewID}, 502, nil)
	f.s.listErr = nil
	f.s.tools[0].Description = "updated"
	f.s.tools = append(f.s.tools, mcpclient.Tool{Name: "second", InputSchema: json.RawMessage(schema)})
	f.request("21", "POST", path, gin.H{"revision": c.Revision, "preview_id": first.PreviewID}, 409, nil)
	p := f.preview(c)
	if strings.Join(p.Changed, ",") != "lookup" || strings.Join(p.Added, ",") != "second" || p.Unchanged != 0 || p.PreviewID == first.PreviewID {
		t.Fatal("preview missed drift")
	}
	f.sql("CREATE TRIGGER fail_sync BEFORE INSERT ON mcp_tools WHEN NEW.name='second' BEGIN SELECT RAISE(ABORT,'injected'); END")
	f.request("21", "POST", path, gin.H{"revision": c.Revision, "preview_id": p.PreviewID}, 500, nil)
	f.sql("DROP TRIGGER fail_sync")
	var list mcp.Catalog
	f.request("21", "GET", "", nil, 200, &list)
	if !list.CanManage || len(list.Connections) != 1 || list.Connections[0].Revision != c.Revision || len(list.Connections[0].Tools) != 1 || binding(list.Connections[0]) != binding(c) {
		t.Fatal("partial sync committed")
	}
	f.s.onList = func() {
		f.request("24", "PUT", "/"+c.ID, gin.H{"name": "changed", "auth_mode": "service", "enabled": true, "endpoint": endpoint, "revision": c.Revision}, 200, nil)
	}
	f.request("21", "POST", path, gin.H{"revision": c.Revision, "preview_id": p.PreviewID}, 409, nil)
	f.s.onList = nil
	if _, err := mcp.Resolve(f.db, "10", "22", binding(c)); err != nil {
		t.Fatal("stale sync modified catalog")
	}
}

func TestMCPWorkspaceAndPolicyRevocation(t *testing.T) {
	f := setup(t)
	create := gin.H{"name": "Search", "endpoint": endpoint, "auth_mode": "service", "enabled": true}
	f.request("22", "POST", "", create, 403, nil)
	f.request("23", "GET", "", nil, 403, nil)
	create["command"] = "untrusted"
	f.request("21", "POST", "", create, 422, nil)
	c := f.review(f.sync(f.create("service")), "auto")
	b := binding(c)
	for _, id := range []string{"22", "23"} {
		f.request(id, "POST", "/"+c.ID+"/sync", gin.H{"revision": c.Revision}, 403, nil)
		f.request(id, "POST", "/"+c.ID+"/test", gin.H{"revision": c.Revision}, 403, nil)
		f.request(id, "PUT", "/"+c.ID+"/tools/"+b.ToolID, gin.H{"revision": c.Revision, "enabled": true, "effect": "write", "policy": "auto"}, 403, nil)
	}
	if _, err := mcp.Resolve(f.db, "11", "23", b); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("foreign workspace tool")
	}
	for _, enabled := range []bool{false, true} {
		f.request("21", "PUT", "/"+c.ID, gin.H{"name": c.Name, "endpoint": c.Endpoint, "auth_mode": c.AuthMode, "revision": c.Revision, "enabled": enabled}, 200, &c)
		if _, err := mcp.Resolve(f.db, "10", "22", b); !errors.Is(err, mcp.ErrDenied) {
			t.Fatal("revived previously pinned call")
		}
		if c.Enabled != enabled || !c.CredentialConfigured {
			t.Fatal("enable toggle dropped token")
		}
	}
	c = f.review(c, "deny")
	if _, err := mcp.Resolve(f.db, "10", "22", binding(c)); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("deny bypassed")
	}
	c = f.review(c, "admin")
	b = binding(c)
	f.sql("UPDATE users SET must_change_password=true WHERE id=22")
	if _, err := f.call("22", b, json.RawMessage(arguments)); !errors.Is(err, mcp.ErrDenied) {
		t.Fatal("revoked account")
	}
	for i, mode := range []string{"service", "service", "personal"} {
		input := gin.H{"name": "Search", "endpoint": endpoint + "/new", "auth_mode": mode, "revision": c.Revision, "enabled": true}
		if i == 1 {
			input["token"] = "private-test-rotated"
		}
		f.request("21", "PUT", "/"+c.ID, input, 200, &c)
		if len(c.Tools) != 0 || c.CredentialConfigured != (i == 1) {
			t.Fatalf("identity change %d retained state", i)
		}
		if mode == "personal" {
			f.request("21", "PUT", "/"+c.ID+"/credential", gin.H{"token": "private-test-owner", "revision": c.Revision}, 200, &c)
		}
		c = f.review(f.sync(c), "auto")
		b.FollowLatest, b.ToolVersionID = true, ""
		if _, err := mcp.Resolve(f.db, "10", "21", b); !errors.Is(err, mcp.ErrDenied) || binding(c).ToolID == b.ToolID {
			t.Fatalf("old binding followed new principal %d", i)
		}
		b = binding(c)
	}
	f.sql("DELETE FROM workspace_has_users WHERE user_id=21")
	if _, err := f.call("21", b, json.RawMessage(arguments)); !errors.Is(err, mcp.ErrDenied) || f.s.calls != 0 {
		t.Fatal("removed member called a tool")
	}
}
