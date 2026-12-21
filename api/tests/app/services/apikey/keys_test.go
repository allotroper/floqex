package apikey_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	model "github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/database/migrations"
	"github.com/allotroper/floqex/api/library/migrate"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func exec(t *testing.T, db *gorm.DB, sql string) {
	t.Helper()
	if err := db.Exec(sql).Error; err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) *gorm.DB {
	t.Helper()
	open := func(d gorm.Dialector) *gorm.DB {
		db, err := gorm.Open(d, &gorm.Config{Logger: logger.Discard})
		if err != nil {
			t.Fatal(err)
		}
		sql, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		if d.Name() == "sqlite" {
			sql.SetMaxOpenConns(1)
		}
		t.Cleanup(func() { sql.Close() })
		return db
	}
	var db *gorm.DB
	if port := os.Getenv("FLOQEX_TEST_HARNESS_PG_PORT"); port != "" {
		if n, err := strconv.Atoi(port); err != nil || n <= 0 || n > 65535 {
			t.Fatal("invalid test PostgreSQL port")
		}
		dsn := "host=127.0.0.1 user=postgres sslmode=disable dbname=harness_test port=" + port
		admin := open(postgres.Open(dsn))
		schema := fmt.Sprintf("apikey_test_%d", time.Now().UnixNano())
		exec(t, admin, "CREATE SCHEMA "+schema)
		t.Cleanup(func() { exec(t, admin, "DROP SCHEMA "+schema+" CASCADE") })
		db = open(postgres.Open(dsn + " search_path=" + schema))
	} else {
		db = open(sqlite.Open(":memory:"))
	}
	prev := snowflake.Node
	snowflake.InitSnowflakeNode()
	t.Cleanup(func() { snowflake.Node = prev })
	migrations.Initialize()
	m := migrate.Migrator{Folder: "../../../../database/migrations", DB: db, Migrator: db.Migrator()}
	for range 2 {
		if err := m.Up(); err != nil {
			t.Fatal(err)
		}
	}
	exec(t, db, "INSERT INTO users(id,name) VALUES (20,'Owner'),(21,'Manager'),(22,'Member'),(23,'Other')")
	exec(t, db, "INSERT INTO workspaces(id,name,type) VALUES (10,'A','custom'),(11,'B','custom')")
	exec(t, db, "INSERT INTO workspace_has_users(id,workspace_id,user_id,role) VALUES (1,10,20,'owner'),(2,10,21,'manager'),(3,10,22,'member'),(4,11,23,'owner')")
	exec(t, db, `INSERT INTO core_apps(id,workspace_id,name,mode) VALUES
		(30,10,'A','workflow'), (31,10,'B','harness'), (32,11,'Other','workflow'), (33,10,'Draft','workflow'),
		(34,10,'Disabled','workflow'), (35,10,'Mismatch','harness'), (36,10,'Missing snapshot','workflow')`)
	exec(t, db, "INSERT INTO core_app_versions(id,workspace_id,app_id,mode,snapshot,draft_revision) VALUES (50,10,31,'harness','{}',1)")
	exec(t, db, `INSERT INTO core_app_releases(id,workspace_id,app_id,mode,enabled,override_configs,version_id) VALUES
		(40,10,30,'workflow',true,'{}',NULL), (41,10,31,'harness',true,NULL,50), (42,11,32,'workflow',true,'{}',NULL),
		(44,10,34,'workflow',false,'{}',NULL), (45,10,35,'harness',true,NULL,50), (46,10,36,'workflow',true,NULL,NULL)`)
	return db
}

func issue(t *testing.T, db *gorm.DB) (apikey.View, string) {
	t.Helper()
	view, token, err := apikey.Create(db, "10", "20", apikey.Input{
		Name: " 服务端 ", Scopes: []string{apikey.ScopeRead, apikey.ScopeRun}, AppIDs: []string{"30"},
	})
	if err != nil || token == "" || view.ID == "" || !view.Enabled || !view.IssuerValid ||
		view.Name != "服务端" || view.Revision != 1 || view.MaskedKey == "" || view.LastUsedAt != nil || view.CreatedAt.IsZero() {
		t.Fatalf("unexpected key creation: %v", err)
	}
	return view, token
}

func TestAPIKeyLifecycle(t *testing.T) {
	db := setup(t)
	view, token := issue(t, db)
	var row model.Key
	sum := sha256.Sum256([]byte(token))
	if err := db.Take(&row).Error; err != nil || row.Digest != hex.EncodeToString(sum[:]) {
		t.Fatalf("missing credential digest: %v", err)
	}
	p, err := apikey.Authenticate(db, token, apikey.ScopeRead, "")
	if err != nil || p.KeyID != view.ID || p.UserID != "20" || p.WorkspaceID != "10" || !slices.Equal(p.AppIDs, []string{"30"}) {
		t.Fatalf("unexpected principal: %v", err)
	}
	keys, err := apikey.List(db, "10", "21")
	if err != nil || len(keys) != 1 || keys[0].LastUsedAt == nil || keys[0].Revision != 1 || keys[0].MaskedKey != row.MaskedKey {
		t.Fatalf("manager list or last usage: %v", err)
	}
	raw, err := json.Marshal(keys)
	if err != nil || strings.Contains(string(raw), token) || strings.Contains(string(raw), row.Digest) {
		t.Fatal("list disclosed credential material")
	}

	enabled := false
	update := apikey.Input{Name: "New", Enabled: &enabled, Scopes: []string{apikey.ScopeRunsRead}, AppIDs: []string{"31"}, Revision: 1}
	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			_, err := apikey.Update(db, "10", "21", view.ID, update)
			results <- err
		}()
	}
	close(start)
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, apikey.ErrConflict) || b == nil && errors.Is(a, apikey.ErrConflict)) {
		t.Fatalf("expected one revision conflict: %v %v", a, b)
	}
	if _, err := apikey.Authenticate(db, token, apikey.ScopeRunsRead, "31"); !errors.Is(err, apikey.ErrUnauthorized) {
		t.Fatalf("disabled credential: %v", err)
	}
	if err := apikey.Revoke(db, "10", "20", view.ID, 1); !errors.Is(err, apikey.ErrConflict) {
		t.Fatalf("stale revocation: %v", err)
	}
	enabled, update.Revision = true, 2
	if v, err := apikey.Update(db, "10", "20", view.ID, update); err != nil || v.Revision != 3 || !v.Enabled {
		t.Fatalf("re-enable: %v", err)
	}
	if _, err := apikey.Authenticate(db, token, apikey.ScopeRun, "30"); !errors.Is(err, apikey.ErrDenied) {
		t.Fatalf("old grant retained: %v", err)
	}
	if p, err := apikey.Authenticate(db, token, apikey.ScopeRunsRead, "31"); err != nil || p.AppMode != "harness" {
		t.Fatalf("new grant missing: %v", err)
	}
	if err := apikey.Revoke(db, "10", "21", view.ID, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := apikey.Authenticate(db, token, apikey.ScopeRunsRead, "31"); !errors.Is(err, apikey.ErrUnauthorized) {
		t.Fatalf("revoked key: %v", err)
	}
	if keys, err := apikey.List(db, "10", "20"); err != nil || len(keys) != 0 {
		t.Fatalf("revoked key retained: %v", err)
	}
}

func TestAPIKeyAuthorization(t *testing.T) {
	db := setup(t)
	apps, err := apikey.PublishedApps(db, "10", nil)
	if err != nil || len(apps) != 2 || apps[0].ID != "30" || apps[1].ID != "31" {
		t.Fatalf("unexpected releases %v: %v", apps, err)
	}
	if empty, err := apikey.PublishedApps(db, "10", []string{}); err != nil || len(empty) != 0 {
		t.Fatalf("empty allowlist: %v", err)
	}
	base := apikey.Input{Name: "A", Scopes: []string{apikey.ScopeRun}, AppIDs: []string{"30"}}
	for _, in := range []apikey.Input{
		{Name: "", Scopes: base.Scopes, AppIDs: base.AppIDs},
		{Name: strings.Repeat("长", 65), Scopes: base.Scopes, AppIDs: base.AppIDs},
		{Name: "A", Scopes: base.Scopes},
		{Name: "A", AppIDs: base.AppIDs},
		{Name: "A", Scopes: []string{"*"}, AppIDs: base.AppIDs},
		{Name: "A", Scopes: []string{apikey.ScopeRun, apikey.ScopeRun}, AppIDs: base.AppIDs},
		{Name: "A", Scopes: base.Scopes, AppIDs: []string{"30", "30"}},
		{Name: "A", Scopes: base.Scopes, AppIDs: []string{"30", "32"}},
		{Name: "A", Scopes: base.Scopes, AppIDs: []string{"33"}},
		{Name: "A", Scopes: base.Scopes, AppIDs: []string{"34"}},
		{Name: "A", Scopes: base.Scopes, AppIDs: []string{"030"}},
	} {
		if _, token, err := apikey.Create(db, "10", "21", in); !errors.Is(err, apikey.ErrInvalid) || token != "" {
			t.Fatalf("invalid grant accepted: %v", err)
		}
	}
	if can, err := apikey.Manageable(db, "10", "22"); err != nil || can {
		t.Fatalf("member can manage: %v", err)
	}
	if _, _, err := apikey.Create(db, "10", "22", base); !errors.Is(err, apikey.ErrDenied) {
		t.Fatalf("member create: %v", err)
	}
	view, token := issue(t, db)
	if _, err := apikey.Authenticate(db, token+"x", apikey.ScopeRun, "30"); !errors.Is(err, apikey.ErrUnauthorized) {
		t.Fatalf("malformed key accepted: %v", err)
	}
	if _, err := apikey.List(db, "10", "22"); !errors.Is(err, apikey.ErrDenied) {
		t.Fatalf("member list: %v", err)
	}
	if err := apikey.Revoke(db, "11", "23", view.ID, 1); !errors.Is(err, apikey.ErrNotFound) {
		t.Fatalf("cross-workspace revoke: %v", err)
	}
	base.Revision = 1
	if _, err := apikey.Update(db, "10", "20", view.ID, base); !errors.Is(err, apikey.ErrInvalid) {
		t.Fatalf("missing enabled: %v", err)
	}
	for _, id := range []string{"", "31", "32"} {
		if _, err := apikey.Authenticate(db, token, apikey.ScopeRun, id); !errors.Is(err, apikey.ErrDenied) {
			t.Fatalf("unexpected run grant %q: %v", id, err)
		}
	}
	if _, err := apikey.Authenticate(db, token, apikey.ScopeRunsRead, "30"); !errors.Is(err, apikey.ErrDenied) {
		t.Fatalf("unexpected status grant: %v", err)
	}
	// Only workflow releases used the legacy blank mode.
	exec(t, db, "UPDATE core_app_releases SET mode='' WHERE app_id IN (30,31)")
	if apps, err := apikey.PublishedApps(db, "10", nil); err != nil || len(apps) != 1 || apps[0].ID != "30" || apps[0].Mode != "workflow" {
		t.Fatalf("legacy release mismatch: %v %v", apps, err)
	}
	if p, err := apikey.AuthorizeRun(db, view.ID, "10", "30"); err != nil || p.AppMode != "workflow" || p.UserID != "20" {
		t.Fatalf("worker binding: %v", err)
	}
	keys, err := apikey.List(db, "10", "20")
	if err != nil || len(keys) != 1 || keys[0].LastUsedAt != nil {
		t.Fatalf("failed request or worker updated usage: %v", err)
	}
	exec(t, db, "UPDATE core_app_releases SET enabled=false WHERE app_id=30")
	if _, err := apikey.AuthorizeRun(db, view.ID, "10", "30"); !errors.Is(err, apikey.ErrDenied) {
		t.Fatalf("unpublished app: %v", err)
	}
	enabled := false
	base.Enabled = &enabled
	if _, err := apikey.Update(db, "10", "20", view.ID, base); err != nil {
		t.Fatalf("disable key after unpublishing: %v", err)
	}
	enabled, base.Revision = true, 2
	if _, err := apikey.Update(db, "10", "20", view.ID, base); !errors.Is(err, apikey.ErrInvalid) {
		t.Fatalf("re-enable unpublished: %v", err)
	}
}

func TestAPIKeyIssuer(t *testing.T) {
	db := setup(t)
	for _, sql := range []string{
		"UPDATE users SET disabled_at=CURRENT_TIMESTAMP WHERE id=20",
		"UPDATE users SET must_change_password=true WHERE id=20",
		"UPDATE users SET session_version=session_version+1 WHERE id=20",
		"UPDATE workspace_has_users SET role='member' WHERE id=1",
		"UPDATE workspace_has_users SET id=9 WHERE id=1",
		"DELETE FROM workspaces WHERE id=10",
	} {
		tx := db.Begin()
		view, token := issue(t, tx)
		exec(t, tx, sql)
		if _, err := apikey.Authenticate(tx, token, apikey.ScopeRun, "30"); !errors.Is(err, apikey.ErrUnauthorized) {
			t.Fatalf("inactive issuer accepted: %v", err)
		}
		if _, err := apikey.AuthorizeRun(tx, view.ID, "10", "30"); !errors.Is(err, apikey.ErrDenied) {
			t.Fatalf("invalid worker binding: %v", err)
		}
		if !strings.HasPrefix(sql, "DELETE") {
			keys, err := apikey.List(tx, "10", "21")
			if err != nil || len(keys) != 1 || keys[0].IssuerValid {
				t.Fatalf("invalid issuer missing from list: %v", err)
			}
			enabled := true
			in := apikey.Input{Name: view.Name, Scopes: view.Scopes, AppIDs: view.AppIDs, Enabled: &enabled, Revision: view.Revision}
			if _, err := apikey.Update(tx, "10", "21", view.ID, in); !errors.Is(err, apikey.ErrDenied) {
				t.Fatalf("invalid issuer reactivated: %v", err)
			}
			if err := apikey.Revoke(tx, "10", "21", view.ID, view.Revision); err != nil {
				t.Fatalf("failed to revoke invalid key: %v", err)
			}
		}
		if err := tx.Rollback().Error; err != nil {
			t.Fatal(err)
		}
	}
}
