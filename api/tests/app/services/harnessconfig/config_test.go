package harnessconfig_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	agent "github.com/allotroper/floqex/api/app/http/controllers/api/v1/agent"
	apphttp "github.com/allotroper/floqex/api/app/http/controllers/api/v1/app"
	plazahttp "github.com/allotroper/floqex/api/app/http/controllers/api/v1/plaza"
	_ "github.com/allotroper/floqex/api/app/http/requests/validators"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_app"
	release "github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/models/user"
	"github.com/allotroper/floqex/api/app/services/app"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/app/services/plaza"
	"github.com/allotroper/floqex/api/app/services/workflow"
	"github.com/allotroper/floqex/api/database/migrations"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/migrate"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const workspace = "111111111111111111"

var owner = user.User{BaseModel: models.BaseModel{ID: "21"}}

func upgrade(t *testing.T, db *gorm.DB) {
	t.Helper()
	migrations.Initialize()
	m := migrate.Migrator{Folder: "../../../../database/migrations", DB: db, Migrator: db.Migrator()}
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
}

func exec(t *testing.T, db *gorm.DB, query string, args ...any) {
	t.Helper()
	if err := db.Exec(query, args...).Error; err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) (*gorm.DB, harness.Scope, cfg.Config) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sql.SetMaxOpenConns(1)
	prev, node := database.DB, snowflake.Node
	database.DB = db
	snowflake.InitSnowflakeNode()
	t.Cleanup(func() { sql.Close(); database.DB = prev; snowflake.Node = node })
	upgrade(t, db)
	exec(t, db, "INSERT INTO users(id,name) VALUES(21,'owner'),(22,'member'),(23,'other')")
	exec(t, db, "INSERT INTO workspace_has_users(id,workspace_id,user_id) VALUES(1,?,21),(2,?,22),(3,12,23)", workspace, workspace)
	exec(t, db, "INSERT INTO core_providers(id,workspace_id,provider_name,remark,secret_config,is_available) VALUES(31,?,'provider','','{}',1),(32,12,'other','','{}',1)", workspace)
	exec(t, db, "INSERT INTO core_provider_models(id,provider_id,model_name,model_type,is_available) VALUES(41,31,'active','llm',1),(42,31,'off','llm',0),(43,32,'outside','llm',1),(44,31,'other','reranker',1)")
	a, err := app.CreateApp(workspace, owner, "Team", core_app.AppModeHarness, "", "")
	if err != nil {
		t.Fatal(err)
	}
	s := harness.Scope{AppID: a.ID, WorkspaceID: workspace, UserID: owner.ID}
	draft, err := cfg.Get(db, s)
	if err != nil || draft.Revision != 1 || draft.RootRole.ID != "root" || a.WorkflowId != nil {
		t.Fatalf("default draft: %+v %v", draft, err)
	}
	return db, s, draft
}

func configured(d cfg.Config) cfg.Config {
	d.RootRole.ProviderID = "31"
	d.RootRole.ModelID = "41"
	d.RootRole.Prompt = "private draft marker"
	d.Roles = []cfg.Role{{ID: "research", Name: "Research", Required: true, Tools: []string{}}}
	d.Delegations = []cfg.Delegation{{From: "root", To: "research"}}
	return d
}

func TestHarnessDraftCAS(t *testing.T) {
	db, s, d := setup(t)
	if _, err := cfg.Save(db, s, d); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.Save(db, s, d); !errors.Is(err, cfg.ErrConflict) {
		t.Fatalf("stale save: %v", err)
	}
	if _, err := cfg.Publish(db, s, d.Revision); !errors.Is(err, cfg.ErrConflict) {
		t.Fatalf("stale publish: %v", err)
	}
	for _, id := range []string{"22", "23"} {
		other := s
		other.UserID = id
		if _, err := cfg.Get(db, other); !errors.Is(err, cfg.ErrDenied) {
			t.Fatalf("read private draft: %v", err)
		}
		if _, err := cfg.Save(db, other, d); !errors.Is(err, cfg.ErrDenied) {
			t.Fatalf("save private draft: %v", err)
		}
		if _, err := cfg.Publish(db, other, 2); !errors.Is(err, cfg.ErrDenied) {
			t.Fatalf("publish private draft: %v", err)
		}
	}
	if _, err := app.CreateApp(workspace, owner, "bad", core_app.AppModeHarness, "", "summary"); err == nil {
		t.Fatal("harness accepted workflow template")
	}
	exec(t, db, "CREATE TRIGGER reject_draft BEFORE INSERT ON harness_drafts BEGIN SELECT RAISE(ABORT,'rejected'); END")
	if _, err := app.CreateApp(workspace, owner, "bad", core_app.AppModeHarness, "", ""); err == nil {
		t.Fatal("creation succeeded without draft")
	}
	harnessHTTP(t)("POST", "/apps", gin.H{"mode": "harness", "name": "bad", "harness_template": "meeting_notes"}, http.StatusInternalServerError, nil)
	var n int64
	if err := db.Table("core_apps").Count(&n).Error; err != nil || n != 1 {
		t.Fatal("partial app persisted")
	}
}

func TestHarnessConfigValidation(t *testing.T) {
	db, s, d := setup(t)
	if _, err := cfg.Debug(db, s, 1); !errors.Is(err, cfg.ErrModelUnavailable) {
		t.Fatalf("debug without model: %v", err)
	}
	if _, err := cfg.Publish(db, s, 1); !errors.Is(err, cfg.ErrModelUnavailable) {
		t.Fatalf("publish without model: %v", err)
	}
	for _, mutate := range []func(*cfg.Config){
		func(c *cfg.Config) { c.Stream, c.Async = true, true },
		func(c *cfg.Config) { c.RootRole.Tools = []string{"shell"} },
		func(c *cfg.Config) { c.Roles[0].ID = "root" },
		func(c *cfg.Config) { c.Delegations = nil },
		func(c *cfg.Config) { c.Delegations = append(c.Delegations, c.Delegations[0]) },
		func(c *cfg.Config) { c.Delegations[0].To = "unknown" },
		func(c *cfg.Config) { c.Delegations[0].From = "research" },
		func(c *cfg.Config) { c.Limits.MaxSteps = 0 },
		func(c *cfg.Config) { c.FailurePolicy = "skip" },
		func(c *cfg.Config) { c.RootRole.ModelID = "42" },
		func(c *cfg.Config) { c.RootRole.ModelID = "44" },
		func(c *cfg.Config) { c.RootRole.ModelID = "43" },
		func(c *cfg.Config) { c.RootRole.ProviderID = "32"; c.RootRole.ModelID = "43" },
		func(c *cfg.Config) { c.Roles[0].ProviderID = "31" },
	} {
		candidate := configured(d)
		mutate(&candidate)
		if _, err := cfg.Save(db, s, candidate); !errors.Is(err, cfg.ErrInvalid) && !errors.Is(err, cfg.ErrModelUnavailable) {
			t.Fatalf("invalid config accepted or wrong validation: %v", err)
		}
	}
	saved, err := cfg.Save(db, s, configured(d))
	if err != nil || saved.Revision != 2 || saved.Roles[0].ModelID != "" {
		t.Fatalf("failed to save inheritance: %v", err)
	}
	runtime, err := cfg.Debug(db, s, 2)
	if err != nil || runtime.Roles[0].ModelID != "41" {
		t.Fatalf("failed to resolve inheritance: %v", err)
	}
	exec(t, db, "UPDATE core_providers SET is_available=0 WHERE id=31")
	if _, err := cfg.Publish(db, s, 2); !errors.Is(err, cfg.ErrModelUnavailable) {
		t.Fatalf("disabled provider: %v", err)
	}
}

func TestHarnessPublishedIsolation(t *testing.T) {
	db, s, d := setup(t)
	member := s
	member.UserID = "22"
	if _, _, err := cfg.Published(db, member); !errors.Is(err, cfg.ErrNotPublished) {
		t.Fatalf("read unpublished config: %v", err)
	}
	a, err := cfg.Save(db, s, configured(d))
	if err != nil {
		t.Fatal(err)
	}
	pub, err := cfg.Publish(db, s, a.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := cfg.Publish(db, s, a.Revision); err != nil || again != pub {
		t.Fatalf("duplicate publication: %+v %v", again, err)
	}
	a.RootRole.Prompt = "next"
	b, err := cfg.Save(db, s, a)
	if err != nil {
		t.Fatal(err)
	}
	if got, _, err := cfg.Published(db, member); err != nil || got.RootRole.Prompt != "private draft marker" {
		t.Fatalf("draft leaked: %v", err)
	}
	if got, err := cfg.Debug(db, s, b.Revision); err != nil || got.RootRole.Prompt != "next" {
		t.Fatalf("debug read stale prompt: %v", err)
	}
	exec(t, db, "CREATE TRIGGER reject_release BEFORE UPDATE ON core_app_releases BEGIN SELECT RAISE(ABORT,'rejected'); END")
	if _, err := cfg.Publish(db, s, b.Revision); err == nil {
		t.Fatal("accepted partial publication")
	}
	var n int64
	if err := db.Model(&release.Version{}).Count(&n).Error; err != nil || n != 1 {
		t.Fatal("orphaned version after failure")
	}
	exec(t, db, "DROP TRIGGER reject_release")
	next, err := cfg.Publish(db, s, b.Revision)
	if err != nil || next.VersionID == pub.VersionID || next.ReleaseID != pub.ReleaseID {
		t.Fatalf("wrong version topology: %+v %v", next, err)
	}
	var original release.Version
	if err := db.Where("id=?", pub.VersionID).Take(&original).Error; err != nil || !strings.Contains(original.Snapshot, "private draft marker") {
		t.Fatal("original snapshot changed")
	}
	if got, id, err := cfg.Published(db, member); err != nil || id != next.VersionID || got.RootRole.Prompt != "next" {
		t.Fatalf("current snapshot: %v", err)
	}
	exec(t, db, "UPDATE core_provider_models SET is_available=0 WHERE id=41")
	if _, _, err := cfg.Published(db, member); !errors.Is(err, cfg.ErrModelUnavailable) {
		t.Fatalf("revoked model allowed: %v", err)
	}
	exec(t, db, "DELETE FROM workspace_has_users WHERE user_id=22")
	if _, _, err := cfg.Published(db, member); !errors.Is(err, cfg.ErrDenied) {
		t.Fatalf("revoked member access: %v", err)
	}
}

func TestHarnessRoleReferences(t *testing.T) {
	db, s, d := setup(t)
	target, err := app.CreateApp(workspace, user.User{BaseModel: models.BaseModel{ID: "22"}}, "target", core_app.AppModeHarness, "", "")
	if err != nil {
		t.Fatal(err)
	}
	other := harness.Scope{WorkspaceID: workspace, UserID: "22", AppID: target.ID}
	ref := cfg.Role{ID: "a", Name: "alias", AppID: target.ID}
	d = configured(d)
	d.RootRole.AllowTemporary = true
	d.Roles[0].AllowTemporary = true
	d.Roles = append(d.Roles, ref, cfg.Role{ID: "b", Name: "follow", AppID: target.ID, FollowLatest: true})
	d.Delegations = append(d.Delegations, cfg.Delegation{From: "root", To: "a"}, cfg.Delegation{From: "root", To: "b"})
	if _, err := cfg.Save(db, s, d); !errors.Is(err, cfg.ErrNotPublished) {
		t.Fatalf("unpublished reference: %v", err)
	}
	child, err := cfg.Get(db, other)
	if err != nil {
		t.Fatal(err)
	}
	child = configured(child)
	child.RootRole.Prompt = "hidden target instructions"
	child, err = cfg.Save(db, other, child)
	if err != nil {
		t.Fatal(err)
	}
	first, err := cfg.Publish(db, other, child.Revision)
	if err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []func(*cfg.Role){
		func(r *cfg.Role) { r.Prompt = "override" },
		func(r *cfg.Role) { r.AppID = s.AppID },
		func(r *cfg.Role) { r.Tools = []string{"quote"} },
		func(r *cfg.Role) { r.AllowTemporary = true },
		func(r *cfg.Role) { r.ModelID = "41"; r.ProviderID = "31" },
		func(r *cfg.Role) { r.FollowLatest = true; r.VersionID = first.VersionID },
	} {
		bad := ref
		mutation(&bad)
		d.Roles[1] = bad
		if _, err := cfg.Save(db, s, d); !errors.Is(err, cfg.ErrInvalid) {
			t.Fatalf("invalid reference: %v", err)
		}
	}
	d.Roles[1] = ref
	d.Delegations[0].From = "a"
	if _, err := cfg.Save(db, s, d); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatalf("delegation from alias: %v", err)
	}
	d.Delegations[0].From = "root"
	saved, err := cfg.Save(db, s, d)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(saved)
	if bytes.Contains(encoded, []byte("hidden target instructions")) || !saved.RootRole.AllowTemporary || !saved.Roles[0].AllowTemporary || saved.Roles[1].VersionID != first.VersionID || saved.Roles[2].VersionID != "" {
		t.Fatal("lost local flags, leaked target prompt or saved incorrect binding")
	}
	parentRelease, err := cfg.Publish(db, s, saved.Revision)
	if err != nil {
		t.Fatal(err)
	}
	child.RootRole.Prompt = "second"
	child, err = cfg.Save(db, other, child)
	if err != nil {
		t.Fatal(err)
	}
	second, err := cfg.Publish(db, other, child.Revision)
	if err != nil {
		t.Fatal(err)
	}
	runtime, _, err := cfg.Published(db, s)
	if err != nil {
		t.Fatal(err)
	}
	fixed, fid, err := cfg.Resolve(db, s, runtime.Roles[1])
	if err != nil || fid != first.VersionID || fixed.RootRole.Prompt != "hidden target instructions" || len(fixed.Roles) != 1 {
		t.Fatalf("fixed version drift: %v", err)
	}
	live, lid, err := cfg.Resolve(db, s, runtime.Roles[2])
	if err != nil || lid != second.VersionID || live.RootRole.Prompt != "second" {
		t.Fatalf("floating reference pinned: %v", err)
	}
	ref.VersionID = parentRelease.VersionID
	if _, _, err := cfg.Resolve(db, s, ref); !errors.Is(err, cfg.ErrNotPublished) {
		t.Fatalf("foreign version accepted: %v", err)
	}
	exec(t, db, "UPDATE core_apps SET workspace_id=12 WHERE id=?", other.AppID)
	if _, _, err := cfg.Resolve(db, s, runtime.Roles[1]); !errors.Is(err, cfg.ErrDenied) {
		t.Fatalf("cross-workspace reference: %v", err)
	}
	exec(t, db, "UPDATE core_apps SET workspace_id=? WHERE id=?", workspace, other.AppID)
	exec(t, db, "UPDATE core_app_releases SET enabled=0 WHERE app_id=?", other.AppID)
	if _, _, err := cfg.Resolve(db, s, runtime.Roles[1]); !errors.Is(err, cfg.ErrNotPublished) {
		t.Fatalf("disabled alias still runnable: %v", err)
	}
}

func harnessHTTP(t *testing.T) func(method, path string, body any, status int, dst any) string {
	t.Helper()
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("current_user_id", owner.ID); c.Set("current_user", owner) })
	ac := new(apphttp.AppController)
	pc := new(plazahttp.PlazaController)
	group := r.Group("/v1/workspace/:workspace_id")
	group.POST("/apps", ac.Store)
	group.GET("/apps/:app_id/harness/draft", ac.GetHarnessDraft)
	group.PUT("/apps/:app_id/harness/draft", ac.SaveHarnessDraft)
	group.POST("/apps/:app_id/harness/debug-runs", agent.Submit(harness.OriginDebug))
	group.POST("/apps/:app_id/release", ac.Release)
	group.GET("/released", pc.ShowReleasedApps)
	group.POST("/apps/:app_id/run", pc.RunReleasedApp)
	return func(method, path string, body any, status int, dst any) string {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/v1/workspace/"+workspace+path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: expected HTTP %d, got %d: %s", method, path, status, w.Code, w.Body.String())
		}
		result := struct {
			Status *int `json:"status"`
			Data   any  `json:"data"`
		}{Data: dst}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.Status == nil || (*result.Status == 0) != (status < 400) {
			t.Fatalf("%s %s: business status inconsistent with HTTP %d: %s", method, path, status, w.Body.String())
		}
		return w.Body.String()
	}
}

func TestHarnessRoleIDs(t *testing.T) {
	db, s, d := setup(t)
	call := harnessHTTP(t)
	path := "/apps/" + s.AppID + "/harness/draft"
	for _, edit := range []func(*cfg.Role){
		func(r *cfg.Role) { r.Name = "改名" },
		func(r *cfg.Role) { r.PublicID = new("other") },
		func(r *cfg.Role) { r.ID = "other" },
	} {
		attempt := d
		edit(&attempt.RootRole)
		call("PUT", path, attempt, 422, nil)
	}
	var unchanged cfg.Config
	call("GET", path, nil, 200, &unchanged)
	if unchanged.Revision != d.Revision || unchanged.RootRole.Name != "主智能体" || unchanged.RootRole.OutputID() != "root" {
		t.Fatal("a rejected root edit changed the draft")
	}
	c := configured(d)
	c.Roles[0].PublicID = new("fact-check")
	call("PUT", path, c, 200, nil)
	var saved cfg.Config
	raw := call("GET", path, nil, 200, &saved)
	if !strings.Contains(raw, `"node_id":"fact-check"`) || strings.Contains(raw, `"role_id"`) ||
		saved.RootRole.ID != "root" || saved.Roles[0].ID != "research" || saved.Delegations[0].To != "research" {
		t.Fatal("role IDs must be saved independently of the delegation graph")
	}

	// Invalid or duplicate IDs must not advance the draft revision. Check
	// collisions with both an existing alias and an implicit default.
	for _, id := range []string{"fact-check", "root", "start", "end", "a.b", "temp:3", "a b", strings.Repeat("x", 65)} {
		candidate := saved
		candidate.Roles = append(candidate.Roles, cfg.Role{ID: "second", Name: "Review", PublicID: new(id)})
		call("PUT", path, candidate, 422, nil)
	}
	// Supporting the old spelling must not bypass strict draft decoding.
	body, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"role_id", "node_typo"} {
		replaced := strings.Replace(string(body), `"node_id":`, `"`+field+`":"legacy","node_id":`, 1)
		call("PUT", path, json.RawMessage(replaced), 400, nil)
	}

	saved.Roles[0].PublicID = nil
	saved.Roles[0].Name = "新显示名"
	var renamed cfg.Config
	call("PUT", path, saved, 200, &renamed)
	if renamed.Roles[0].Name != "新显示名" || renamed.Roles[0].OutputID() != "fact-check" {
		t.Fatal("omitted fields or renamed roles changed existing IDs")
	}
	renamed.Roles[0].PublicID = new("")
	call("PUT", path, renamed, 200, nil)
	var reset cfg.Config
	call("GET", path, nil, 200, &reset)
	if reset.RootRole.OutputID() != "root" || reset.Roles[0].OutputID() != "research" {
		t.Fatal("explicit empty IDs did not restore defaults")
	}
	// A previously saved root identity must survive ordinary edits. Omitting
	// its ID keeps the value, while an explicit reset would change it.
	reset.RootRole.Name, reset.RootRole.PublicID = "总编", new("editor")
	payload, err := json.Marshal(reset)
	if err != nil {
		t.Fatal(err)
	}
	legacy := strings.ReplaceAll(string(payload), `"node_id":`, `"role_id":`)
	exec(t, db, "UPDATE harness_drafts SET config=? WHERE app_id=?", legacy, s.AppID)
	var checkpoint cfg.Config
	if err := json.Unmarshal([]byte(legacy), &checkpoint); err != nil || checkpoint.RootRole.OutputID() != "editor" {
		t.Fatalf("old run identity unreadable: %v", err)
	}
	reset.RootRole.PublicID = new("")
	call("PUT", path, reset, 422, nil)
	reset.RootRole.PublicID = nil
	reset.RootRole.Prompt = "更新指令"
	var updated cfg.Config
	call("PUT", path, reset, 200, &updated)
	if updated.RootRole.OutputID() != "editor" || updated.RootRole.Name != "总编" || updated.RootRole.Prompt != "更新指令" {
		t.Fatal("saving root settings changed its existing identity")
	}
	pub, err := cfg.Publish(db, s, updated.Revision)
	if err != nil {
		t.Fatal(err)
	}
	old, err := json.Marshal(updated)
	if err != nil {
		t.Fatal(err)
	}
	reserved := strings.Replace(string(old), `"node_id":"editor"`, `"role_id":"start"`, 1)
	exec(t, db, "UPDATE harness_drafts SET config=? WHERE app_id=?", reserved, s.AppID)
	exec(t, db, "UPDATE core_app_versions SET snapshot=? WHERE id=?", reserved, pub.VersionID)
	var editable cfg.Config
	call("GET", path, nil, 200, &editable)
	if editable.RootRole.OutputID() != "root" || editable.RootRole.Name != "总编" {
		t.Fatal("reserved legacy root alias could not be repaired in the draft")
	}
	call("PUT", path, editable, 200, nil)
	release, _, err := cfg.Published(db, s)
	if err != nil || release.RootRole.OutputID() != "start" {
		t.Fatalf("repair changed an immutable release: %v", err)
	}
}

func TestHarnessDraftHTTP(t *testing.T) {
	_, s, d := setup(t)
	call := harnessHTTP(t)
	path := "/apps/" + s.AppID
	call("GET", path+"/harness/draft", nil, 200, nil)
	call("PUT", path+"/harness/draft", configured(d), 200, nil)
	call("PUT", path+"/harness/draft", configured(d), 409, nil)
	call("POST", path+"/release", gin.H{"draft_revision": 2}, 200, nil)
	rows := call("GET", "/released", nil, 200, nil)
	if strings.Contains(rows, "override_configs") || strings.Contains(rows, "private draft marker") || !strings.Contains(rows, "\"execution_mode\":\"harness\"") {
		t.Fatalf("unsafe plaza row: %s", rows)
	}
	call("POST", path+"/run", gin.H{"query": "check"}, 422, nil)
}

func TestWorkflowVersionBackfill(t *testing.T) {
	db, _, _ := setup(t)
	appRow, err := app.CreateApp(workspace, owner, "old", core_app.AppModeWorkflow, "", "summary")
	if err != nil {
		t.Fatal(err)
	}
	pub, err := workflow.PublishAppWorkflow(appRow, owner.ID)
	if err != nil || pub.VersionID == nil {
		t.Fatalf("workflow publication: %v", err)
	}
	exec(t, db, "DELETE FROM core_app_versions")
	exec(t, db, "UPDATE core_app_releases SET mode='',version_id=NULL")
	// More than one migration batch, including disabled and malformed snapshots.
	for i := range 36 {
		exec(t, db, "INSERT INTO core_apps(id,workspace_id,name,mode) VALUES(?,?,'legacy','workflow')", 100+i, workspace)
		graph := *pub.OverrideConfigs
		if i == 1 {
			graph = json.RawMessage(`{"workflow":{"graph":{"nodes":[null]}}}`)
		}
		exec(t, db, "INSERT INTO core_app_releases(id,workspace_id,app_id,mode,enabled,override_configs) VALUES(?,?,?,'workflow',?,?)", 200+i, workspace, 100+i, i != 0, graph)
	}
	for range 2 {
		exec(t, db, "DELETE FROM migrations WHERE migration='2026_12_17_000003_add_harness_config'")
		upgrade(t, db)
	}
	var n int64
	if err := db.Model(&release.Version{}).Count(&n).Error; err != nil || n != 35 {
		t.Fatalf("backfill count %d: %v", n, err)
	}
	current, err := plaza.GetWorkspaceRelease(workspace, appRow.ID)
	if err != nil || current.Mode != "" || current.VersionID == nil || *current.VersionID != pub.ID || current.OverrideConfigs == nil || !bytes.Equal(*pub.OverrideConfigs, *current.OverrideConfigs) {
		t.Fatalf("legacy release modified: %v", err)
	}
	if _, err := plaza.LoadWorkflowGraphFromRelease(current); err != nil {
		t.Fatal(err)
	}
}
