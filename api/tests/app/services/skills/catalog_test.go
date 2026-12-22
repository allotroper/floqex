package skills_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	controller "github.com/allotroper/floqex/api/app/http/controllers/api/v1/skills"
	model "github.com/allotroper/floqex/api/app/models/skills"
	"github.com/allotroper/floqex/api/app/services/skills"
	"github.com/allotroper/floqex/api/database/migrations"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/migrate"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/allotroper/floqex/api/tests/internal/skillstore"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type fixture struct {
	t              *testing.T
	db             *gorm.DB
	router         *gin.Engine
	adminToken     string
	adminWorkspace string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	return setupDB(t, sqlite.Open(":memory:"))
}

func setupDB(t *testing.T, dialector gorm.Dialector) *fixture {
	t.Helper()
	db, err := gorm.Open(dialector, &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	oldDB, node := database.DB, snowflake.Node
	snowflake.InitSnowflakeNode()
	database.DB = db
	t.Cleanup(func() { conn.Close(); database.DB = oldDB; snowflake.Node = node })
	migrations.Initialize()
	m := migrate.Migrator{Folder: "../../../../database/migrations", DB: db, Migrator: db.Migrator()}
	for range 2 {
		if err = m.Up(); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{
		"INSERT INTO workspaces(id,name,type) VALUES(10,'first','custom'),(11,'other','custom')",
		"INSERT INTO users(id,name) VALUES(21,'owner'),(22,'member'),(23,'outside'),(24,'manager')",
		"INSERT INTO workspace_has_users(id,workspace_id,user_id,role) VALUES(1,10,21,'owner'),(2,10,22,'member'),(3,11,23,'owner'),(4,10,24,'manager'),(5,11,22,'member')",
	} {
		if err = db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("current_user_id", c.GetHeader("Test-User")) })
	controller.Register(r.Group("/v1/workspace/:workspace_id"))
	return &fixture{t: t, db: db.WithContext(skillstore.NewContext(t.Context())), router: r}
}

func (f *fixture) request(user, method, path string, body any, want int, dst any) {
	f.t.Helper()
	var buf bytes.Buffer
	media := "application/json"
	if data, ok := body.([]byte); ok {
		form := multipart.NewWriter(&buf)
		if f.adminToken == "" {
			if err := form.WriteField("scope", "personal"); err != nil {
				f.t.Fatal(err)
			}
		}
		part, err := form.CreateFormFile("file", "example.zip")
		if err != nil {
			f.t.Fatal(err)
		}
		if _, err = part.Write(data); err != nil {
			f.t.Fatal(err)
		}
		if err = form.Close(); err != nil {
			f.t.Fatal(err)
		}
		media = form.FormDataContentType()
	} else if err := json.NewEncoder(&buf).Encode(body); err != nil {
		f.t.Fatal(err)
	}
	base := "/v1/workspace/10/skills"
	if f.adminToken != "" {
		base = "/admin/v1/skills"
		if f.adminWorkspace != "" {
			base = "/admin/v1/workspaces/" + f.adminWorkspace + "/skills"
		}
	}
	req := httptest.NewRequest(method, base+path, &buf).WithContext(f.db.Statement.Context)
	if f.adminToken != "" {
		req.Header.Set("Authorization", "Bearer "+f.adminToken)
	} else {
		req.Header.Set("Test-User", user)
	}
	req.Header.Set("Content-Type", media)
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	var env struct {
		Status int
		Data   json.RawMessage
	}
	if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &env) != nil || (want == http.StatusOK) != (env.Status == 0) {
		f.t.Fatalf("%s %s got %d want %d: %s", method, path, w.Code, want, w.Body.String())
	}
	if dst != nil {
		if err := json.Unmarshal(env.Data, dst); err != nil {
			f.t.Fatal(err)
		}
	}
}

func TestSkillCatalogLifecycle(t *testing.T) {
	dialects(t, lifecycle)
}

func dialects(t *testing.T, run func(*testing.T, *fixture)) {
	t.Helper()
	t.Run("sqlite", func(t *testing.T) { run(t, setup(t)) })
	if port := os.Getenv("FLOQEX_TEST_HARNESS_PG_PORT"); port != "" {
		t.Run("postgres", func(t *testing.T) {
			n, err := strconv.Atoi(port)
			if err != nil || n < 1 || n > 65535 {
				t.Fatal("invalid test port")
			}
			dsn := "host=127.0.0.1 user=postgres sslmode=disable dbname=harness_test port=" + strconv.Itoa(n)
			admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
			if err != nil {
				t.Fatal(err)
			}
			conn, err := admin.DB()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { conn.Close() })
			schema := "skills_test_" + strings.ToLower(rand.Text())
			if err = admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
					t.Error(err)
				}
			})
			run(t, setupDB(t, postgres.Open(dsn+" search_path="+schema)))
		})
	}
}

func lifecycle(t *testing.T, f *fixture) {
	makeDraft := gin.H{"scope": "workspace", "name": "first", "description": "test", "body": "first body", "files": gin.H{"scripts/main.py": "def main(args): return args"}}
	f.request("22", "POST", "", makeDraft, 403, nil)
	var s skills.Skill
	f.request("24", "POST", "", makeDraft, 200, &s)
	if s.Enabled || s.VersionID != "" || !s.HasDraft || s.Revision != 1 || s.Source != "manual" {
		t.Fatalf("wrong initial draft: %+v", s)
	}
	p := "/" + s.ID
	f.request("22", "GET", p, nil, 403, nil)
	f.request("21", "PUT", p+"/enabled", gin.H{"revision": 1, "enabled": true}, 422, nil)
	f.request("21", "POST", p+"/publish", gin.H{"revision": 1}, 200, &s)
	if !s.Enabled || s.VersionID == "" || s.HasDraft || s.Revision != 2 {
		t.Fatalf("wrong release: %+v", s)
	}
	first := skills.Binding{SkillID: s.ID, VersionID: s.VersionID}
	var persisted model.Skill
	if err := f.db.Take(&persisted, "id=?", s.ID).Error; err != nil || persisted.Draft != (model.Document{}) {
		t.Fatalf("draft persisted after publication: %v", err)
	}
	f.request("21", "POST", p+"/publish", gin.H{"revision": 1}, 409, nil)
	f.request("21", "POST", p+"/publish", gin.H{"revision": 2}, 422, nil)
	update := gin.H{"revision": 2, "name": "second", "description": "test 2", "body": "second body"}
	f.request("21", "PUT", p, update, 422, nil)
	update["files"] = gin.H{}
	f.request("22", "PUT", p, update, 403, nil)
	f.request("21", "PUT", p, update, 200, &s)
	if !s.HasDraft || s.Name != "first" || s.Revision != 3 || !s.Enabled {
		t.Fatalf("draft replaced release: %+v", s)
	}
	var current skills.Detail
	f.request("22", "GET", p, nil, 200, &current)
	if current.Draft != nil || current.Skill.HasDraft || current.Published.Body != "first body" {
		t.Fatalf("unpublished data exposed: %+v", current)
	}
	f.request("24", "GET", p, nil, 200, &current)
	if current.Draft == nil || current.Draft.Body != "second body" || current.Published.Body != "first body" {
		t.Fatal("manager did not see both versions")
	}
	var catalog skills.Catalog
	f.request("22", "GET", "", nil, 200, &catalog)
	if catalog.CanManage || len(catalog.Skills) != 3 || catalog.Skills[2].HasDraft || catalog.Skills[2].Name != "first" {
		t.Fatalf("member catalog: %+v", catalog)
	}
	f.request("21", "POST", p+"/publish", gin.H{"revision": 3}, 200, &s)
	if s.VersionID == first.VersionID || s.Name != "second" || s.HasDraft {
		t.Fatal("expected independent release")
	}
	latest := skills.Binding{SkillID: s.ID, FollowLatest: true, Mode: skills.Always}
	for _, tc := range []struct {
		b                   skills.Binding
		body, version, mode string
	}{
		{first, "first body", first.VersionID, "on_demand"},
		{latest, "second body", s.VersionID, "always"},
	} {
		items, err := skills.Resolve(f.db, "10", "22", []skills.Binding{tc.b}, false)
		if err != nil || len(items) != 1 || items[0].Body != tc.body || items[0].Binding.VersionID != tc.version || items[0].Binding.Mode != tc.mode || items[0].Binding.FollowLatest {
			t.Fatalf("resolved wrong content: %+v %v", items, err)
		}
	}
	f.request("24", "PUT", p+"/enabled", gin.H{"revision": 4}, 422, nil)
	f.request("24", "PUT", p+"/enabled", gin.H{"revision": 4, "enabled": false}, 200, &s)
	if s.Enabled {
		t.Fatal("explicit false ignored")
	}
	if _, err := skills.Resolve(f.db, "10", "24", []skills.Binding{first}, false); !errors.Is(err, skills.ErrDenied) {
		t.Fatal("disabled skill still resolved", err)
	}
	f.request("21", "PUT", p+"/enabled", gin.H{"revision": 5, "enabled": true}, 200, &s)
	f.request("21", "DELETE", p+"?revision=5", nil, 409, nil)
	f.request("21", "DELETE", p+"?revision=6", nil, 200, &s)
	f.request("21", "GET", p, nil, 403, nil)
	if _, err := skills.Resolve(f.db, "10", "21", []skills.Binding{latest}, false); !errors.Is(err, skills.ErrDenied) {
		t.Fatal("archived skill resolved", err)
	}
}

func TestSkillIsolationAndReview(t *testing.T) {
	f := setup(t)
	f.request("23", "GET", "", nil, 403, nil)
	var catalog skills.Catalog
	f.request("21", "GET", "", nil, 200, &catalog)
	if !catalog.CanManage || len(catalog.Skills) < 1 || catalog.Skills[0].Scope != skills.Builtin {
		t.Fatalf("missing builtin: %+v", catalog)
	}
	b := catalog.Skills[0]
	builtin := skills.Binding{SkillID: b.ID, VersionID: b.VersionID}
	if result, err := skills.Resolve(f.db, "10", "22", []skills.Binding{builtin}, false); err != nil || result[0].Body == "" {
		t.Fatal("missing builtin content", err)
	}
	f.request("21", "DELETE", "/"+b.ID+"?revision=1", nil, 403, nil)
	f.request("22", "POST", "", gin.H{"scope": "personal", "source": "agent", "name": "forged", "description": "desc", "body": "text"}, 422, nil)
	id, err := skills.CreateAgentDraft(f.db, "10", "22", "suggested", "test", "suggestion")
	if err != nil {
		t.Fatal(err)
	}
	var d skills.Detail
	f.request("22", "GET", "/"+id, nil, 200, &d)
	if d.Skill.Source != "agent" || d.Skill.Scope != skills.Personal || d.Published != nil || d.Skill.Enabled {
		t.Fatal("agent draft escaped review")
	}
	if _, err := skills.Inspect(f.db, "10", "22", []skills.Binding{{SkillID: id, FollowLatest: true}}, true); !errors.Is(err, skills.ErrDenied) {
		t.Fatal("agent draft resolved prematurely", err)
	}
	s, err := skills.MemberLibrary(f.db, "10", "22").Publish(id, 1)
	if err != nil {
		t.Fatal(err)
	}
	binding := skills.Binding{SkillID: id, VersionID: s.VersionID}
	for _, tc := range []struct {
		w, u     string
		personal bool
		bindings []skills.Binding
	}{
		{"10", "21", true, []skills.Binding{binding}},
		{"11", "22", true, []skills.Binding{binding}},
		{"10", "22", false, []skills.Binding{binding}},
		{"10", "22", true, []skills.Binding{builtin}},
		{"10", "22", true, []skills.Binding{{SkillID: id, VersionID: b.VersionID}}},
		{"10", "22", true, []skills.Binding{binding, binding}},
		{"10", "22", true, []skills.Binding{{SkillID: id, VersionID: s.VersionID, FollowLatest: true}}},
		{"10", "22", true, []skills.Binding{{SkillID: id, VersionID: s.VersionID, Mode: "unexpected"}}},
		{"10", "22", true, make([]skills.Binding, 9)},
	} {
		if items, err := skills.Resolve(f.db, tc.w, tc.u, tc.bindings, tc.personal); err == nil || len(items) > 0 {
			t.Fatal("unauthorized binding accepted", tc)
		}
	}
	f.request("21", "GET", "/"+id, nil, 403, nil)
	f.request("21", "PUT", "/"+id+"/enabled", gin.H{"enabled": false, "revision": 2}, 403, nil)
	f.request("22", "PUT", "/"+id, gin.H{"revision": 2, "name": "not shared", "description": "private", "body": "sensitive changes", "files": gin.H{}}, 200, &s)
	var shared skills.Skill
	f.request("22", "POST", "/"+id+"/submit", gin.H{"revision": 3}, 200, &shared)
	f.request("22", "POST", "/"+id+"/submit", gin.H{"revision": 3}, 409, nil)
	if shared.Scope != "workspace" || shared.ID == id || shared.Enabled || !shared.HasDraft {
		t.Fatalf("wrong submission: %+v", shared)
	}
	f.request("22", "GET", "/"+shared.ID, nil, 403, nil)
	f.request("21", "GET", "/"+shared.ID, nil, 200, &d)
	if d.Draft == nil || d.Draft.Body != "suggestion" || d.Draft.Name != "suggested" || d.Published != nil {
		t.Fatal("submission exposed later personal edits")
	}
	f.request("21", "POST", "/"+shared.ID+"/publish", gin.H{"revision": 1}, 200, &shared)
	if _, err := skills.Resolve(f.db, "10", "22", []skills.Binding{{SkillID: shared.ID, VersionID: s.VersionID}}, false); !errors.Is(err, skills.ErrDenied) {
		t.Fatal("cross-skill version accepted", err)
	}
	if err := f.db.Exec("UPDATE users SET must_change_password=? WHERE id=22", true).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := skills.Resolve(f.db, "10", "22", []skills.Binding{binding}, true); !errors.Is(err, skills.ErrDenied) {
		t.Fatal("forced password change bypassed", err)
	}
}

type guardedStore struct {
	skillstore.Store
	onPut          func()
	corrupt        bool
	deleted, reads int
}

func (s *guardedStore) Put(ctx context.Context, key string, data []byte) error {
	if s.onPut != nil {
		s.onPut()
	}
	return s.Store.Put(ctx, key, data)
}
func (s *guardedStore) Delete(ctx context.Context, key string) error {
	s.deleted++
	return s.Store.Delete(ctx, key)
}
func (s *guardedStore) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	s.reads++
	reader, err := s.Store.Open(ctx, key)
	if err != nil || !s.corrupt {
		return reader, err
	}
	defer reader.Close()
	raw, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}
	// Same size, valid JSON, only the body differs. An integrity check must
	// compare more than the size and metadata.
	return io.NopCloser(bytes.NewReader(bytes.Replace(raw, []byte("version body"), []byte("corrupt body"), 1))), nil
}

func TestSkillStorageIntegrity(t *testing.T) {
	f := setup(t)
	store := &guardedStore{corrupt: true}
	f.db = f.db.WithContext(skills.WithStore(f.t.Context(), store))
	c := skills.Content{Name: "safe", Description: "test", Body: "version body", Files: map[string]string{"scripts/run.py": "def main(args): return args"}}
	s, err := skills.MemberLibrary(f.db, "10", "21").Create("workspace", c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = skills.MemberLibrary(f.db, "10", "21").Publish(s.ID, 1); !errors.Is(err, skills.ErrStorage) || store.deleted != 1 {
		t.Fatal("bad readback did not abort", err)
	}
	store.corrupt = false
	store.onPut = func() {
		if _, err := skills.MemberLibrary(f.db, "10", "21").Save(s.ID, 1, c); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = skills.MemberLibrary(f.db, "10", "21").Publish(s.ID, 1); !errors.Is(err, skills.ErrConflict) || store.deleted != 2 {
		t.Fatal("concurrent draft overwritten", err)
	}
	store.onPut = nil
	published, err := skills.MemberLibrary(f.db, "10", "21").Publish(s.ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	var count int64
	if err = f.db.Model(&model.Version{}).Where("skill_id=?", s.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("lost upload committed: %d %v", count, err)
	}
	store.corrupt = true
	prev := store.reads
	bindings := []skills.Binding{{SkillID: s.ID, VersionID: published.VersionID}}
	items, err := skills.Inspect(f.db, "10", "21", bindings, false)
	if err != nil || len(items) != 1 || items[0].Body != "" || len(items[0].Files) != 1 || items[0].Files["scripts/run.py"] != "" || store.reads != prev {
		t.Fatalf("inspect must not read content: %+v %v", items, err)
	}
	if _, err = skills.Resolve(f.db, "10", "21", bindings, false); !errors.Is(err, skills.ErrStorage) {
		t.Fatal("tampering ignored", err)
	}
	f.request("21", "GET", "/"+s.ID, nil, 503, nil)
}
