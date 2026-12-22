package routes_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/http/controllers/admin"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/site"
	"github.com/allotroper/floqex/api/routes"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestAdminAndSetupLifecycle(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetMaxOpenConns(1)
	old := database.DB
	database.DB = db
	defer func() { database.DB = old }()
	if err := db.AutoMigrate(&site.AdminAccount{}, &site.AdminSession{}, &site.Settings{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&site.Settings{ID: 1, InstallOrigin: "fresh", Revision: 1, MailSource: "environment", RegistrationEnabled: true, EmailVerificationRequired: true}).Error; err != nil {
		t.Fatal(err)
	}
	initial, err := site.EnsureAdmin(db)
	if err != nil || initial == "" {
		t.Fatal("no initial password", err)
	}
	if second, err := site.EnsureAdmin(db); err != nil || second != "" {
		t.Fatal("password issued again", err)
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	routes.RegisterAPIRoutes(r)
	// Exercise the same handlers without the two Redis-backed rate limits.
	r.POST("/login", admin.Login)
	r.PUT("/password", admin.RequireAdmin, admin.ChangePassword)
	call := func(method, path, token string, body gin.H, want int) gin.H {
		t.Helper()
		input, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(input))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: status %d, want %d", method, path, rec.Code, want)
		}
		var out struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		var data gin.H
		if len(out.Data) > 0 && out.Data[0] == '{' {
			if err := json.Unmarshal(out.Data, &data); err != nil {
				t.Fatal(err)
			}
		}
		return data
	}
	const (
		bootstrap = "/v1/meta/bootstrap"
		me        = "/admin/v1/auth/me"
		rename    = "/admin/v1/auth/username"
		setup     = "/admin/v1/setup/complete"
		settings  = "/admin/v1/settings"
	)
	loginAs := func(username, p string, status int) gin.H {
		t.Helper()
		return call("POST", "/login", "", gin.H{"username": username, "password": p}, status)
	}
	login := func(p string, status int) gin.H {
		t.Helper()
		return loginAs(site.DefaultAdminUsername, p, status)
	}
	state := call("GET", bootstrap, "", nil, 200)
	if len(state) != 3 || state["initialized"] != false || state["registration_enabled"] != false {
		t.Fatal("invalid public setup state")
	}
	call("POST", "/v1/auth/login/password", "", nil, 403)
	call("POST", "/v1/workspace", "", nil, 403)
	call("GET", settings, "", nil, 401)
	call("GET", "/admin/v1/files", "", nil, 401)
	call("GET", "/admin/v1/skills", "", nil, 401)
	call("GET", "/admin/v1/mcp/connections", "", nil, 401)
	const domainPolicy = "/admin/v1/mcp/domain-policy"
	catalogPaths := []string{"/admin/v1/catalog/workspaces", "/admin/v1/workspaces/10/skills", "/admin/v1/workspaces/10/mcp/connections", domainPolicy}
	for _, path := range catalogPaths {
		call("GET", path, "", nil, 401)
	}
	call("PUT", "/admin/v1/settings/files", "", nil, 401)
	call("PUT", domainPolicy, "", nil, 401)
	call("PUT", rename, "", gin.H{"username": "operator"}, 401)
	first := login(initial, 200)
	if first["must_change_password"] != true {
		t.Fatal("initial password unrestricted")
	}
	oldToken := first["token"].(string)
	call("GET", settings, oldToken, nil, 403)
	call("GET", "/admin/v1/files", oldToken, nil, 403)
	call("GET", "/admin/v1/skills", oldToken, nil, 403)
	call("GET", "/admin/v1/mcp/connections", oldToken, nil, 403)
	for _, path := range catalogPaths {
		call("GET", path, oldToken, nil, 403)
	}
	call("PUT", "/admin/v1/settings/files", oldToken, nil, 403)
	call("PUT", domainPolicy, oldToken, nil, 403)
	call("POST", setup, oldToken, nil, 403)
	call("PUT", rename, oldToken, gin.H{"username": "operator"}, 403)
	changed := call("PUT", "/password", oldToken, gin.H{"password": initial, "new_password": "replacement", "new_password_confirm": "replacement"}, 200)
	token := changed["token"].(string)
	call("GET", me, oldToken, nil, 401)
	login(initial, 401)
	call("GET", "/admin/v1/users", token, nil, 403)
	call("GET", "/admin/v1/files", token, nil, 403)
	call("GET", "/admin/v1/skills", token, nil, 403)
	call("GET", "/admin/v1/mcp/connections", token, nil, 403)
	for _, path := range catalogPaths {
		call("GET", path, token, nil, 403)
	}
	call("GET", "/admin/v1/settings/files", token, nil, 403)
	call("PUT", domainPolicy, token, nil, 403)
	call("PUT", settings, token, nil, 403)
	call("PUT", rename, token, gin.H{"username": "operator"}, 403)
	checkServer := func(data gin.H, url, prefix string) {
		t.Helper()
		server, ok := data["server"].(map[string]any)
		if !ok || len(server) != 2 || server["url"] != url || server["api_prefix"] != prefix {
			t.Fatal("unexpected server settings")
		}
	}
	checkServer(call("GET", settings, token, nil, 200), "", "/api")
	payload := gin.H{"revision": 1, "registration_enabled": false, "email_verification_required": true, "mail": gin.H{"source": "database"}}
	const gateway = "https://gateway.example.com:8443"
	payload["server"] = gin.H{"url": gateway + "/", "api_prefix": "/team/api/"}
	call("POST", setup, token, payload, 422)
	if s, err := site.Load(db); err != nil || s.InitializedAt != nil || s.Revision != 1 || !s.RegistrationEnabled || s.ServerURL != "" {
		t.Fatal("invalid settings partially persisted", err)
	}
	payload["mail"] = gin.H{"source": "disabled"}
	for _, invalid := range []any{
		nil, gin.H{}, gin.H{"url": nil, "api_prefix": "/api"}, gin.H{"url": gateway},
		gin.H{"url": gateway + "?debug", "api_prefix": "/api"}, gin.H{"url": gateway, "api_prefix": "/a/../b"},
	} {
		payload["server"] = invalid
		call("POST", setup, token, payload, 422)
	}
	if s, err := site.Load(db); err != nil || s.InitializedAt != nil || s.MailSource != "environment" || s.Revision != 1 {
		t.Fatal("invalid server settings completed setup or changed mail", err)
	}
	payload["server"] = gin.H{"url": gateway + "/", "api_prefix": "/team/api/"}
	checkServer(call("POST", setup, token, payload, 200), gateway, "/team/api")
	call("POST", setup, token, payload, 409)
	payload["server"] = gin.H{"url": "", "api_prefix": "/api"}
	call("PUT", settings, token, payload, 409)
	checkServer(call("GET", settings, token, nil, 200), gateway, "/team/api")
	state = call("GET", bootstrap, "", nil, 200)
	if len(state) != 3 || state["initialized"] != true || state["registration_enabled"] != false {
		t.Fatal("wrong public settings after setup")
	}
	payload["revision"] = 2
	payload["registration_enabled"] = true
	delete(payload, "server")
	delete(payload, "mail")
	checkServer(call("PUT", settings, token, payload, 200), gateway, "/team/api")
	if s, err := site.Load(db); err != nil || s.InitializedAt == nil || !s.RegistrationEnabled || !s.EmailVerificationRequired || s.MailSource != "disabled" {
		t.Fatal("optional mail or policy not persisted", err)
	}
	payload["revision"] = 3
	payload["server"] = gin.H{"url": gateway, "api_prefix": "/"}
	checkServer(call("PUT", settings, token, payload, 200), gateway, "/")
	payload["revision"] = 4
	payload["server"] = gin.H{"url": "", "api_prefix": "/api"}
	call("PUT", settings, token, payload, 200)
	checkServer(call("GET", settings, token, nil, 200), "", "/api")
	another := login("replacement", 200)["token"].(string)
	var original site.AdminAccount
	if err := db.First(&original).Error; err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{" ", "two names", "one\ntwo", strings.Repeat("运", 65)} {
		call("PUT", rename, token, gin.H{"username": invalid}, 422)
	}
	const username = "运维-Operator"
	updated := call("PUT", rename, token, gin.H{"username": " " + username + " "}, 200)
	if updated["username"] != username || updated["token"] != nil {
		t.Fatal("unexpected username update response")
	}
	if name := call("GET", me, another, nil, 200)["username"]; name != username {
		t.Fatal("existing session did not pick up the new username")
	}
	if _, err := site.IssueSession(db, original); !errors.Is(err, site.ErrStaleSession) {
		t.Fatalf("concurrent login using the old username should fail: %v", err)
	}
	if initial, err := site.EnsureAdmin(db); err != nil || initial != "" {
		t.Fatal("bootstrap replaced a renamed account", err)
	}
	var accounts int64
	if err := db.Model(&site.AdminAccount{}).Count(&accounts).Error; err != nil || accounts != 1 {
		t.Fatal("expected one administrator after rename", err)
	}
	login("replacement", 401)
	renamedSession := loginAs(username, "replacement", 200)["token"].(string)
	resetUser, reset, err := site.ResetPassword(db)
	if err != nil || resetUser != username || reset == "" {
		t.Fatal("reset did not target the renamed account", err)
	}
	for _, revoked := range []string{token, another, renamedSession} {
		call("GET", me, revoked, nil, 401)
		call("GET", domainPolicy, revoked, nil, 401)
		call("PUT", domainPolicy, revoked, nil, 401)
	}
	loginAs(username, "replacement", 401)
	login(reset, 401)
	next := loginAs(username, reset, 200)
	if next["must_change_password"] != true || next["initialized"] != true {
		t.Fatal("wrong state after CLI reset")
	}
	token = next["token"].(string)
	call("GET", settings, token, nil, 403)
	call("POST", "/admin/v1/auth/logout", token, nil, 200)
	call("GET", me, token, nil, 401)
}
