package attachments_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	key "github.com/allotroper/floqex/api/app/models/apikey"
	model "github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/apikey"
	a "github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type memory struct {
	mu         sync.Mutex
	data       map[string][]byte
	putErr     error
	openErr    error
	failDelete bool
}

func (m *memory) Put(_ context.Context, k string, v []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.putErr != nil {
		return m.putErr
	}
	if _, exists := m.data[k]; exists {
		return errors.New("duplicate key")
	}
	m.data[k] = bytes.Clone(v)
	return nil
}
func (m *memory) Open(_ context.Context, k string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.openErr != nil {
		return nil, m.openErr
	}
	if b, ok := m.data[k]; ok {
		return io.NopCloser(bytes.NewReader(b)), nil
	}
	return nil, fs.ErrNotExist
}
func (m *memory) Delete(_ context.Context, k string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failDelete {
		return errors.New("delete failed")
	}
	delete(m.data, k)
	return nil
}

type fixture struct {
	db       *gorm.DB
	mem      *memory
	ctx      context.Context
	now      time.Time
	token    string
	web, api a.Scope
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func setup(t *testing.T) *fixture {
	t.Helper()
	t.Setenv("APPENV_CHAT_IMAGES_ENABLED", "true")
	t.Setenv("APPENV_CHAT_IMAGES_WORKSPACES", "10")
	old := snowflake.Node
	snowflake.InitSnowflakeNode()
	t.Cleanup(func() { snowflake.Node = old })
	f := &fixture{mem: &memory{data: map[string][]byte{}}, now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	open := func(dialect gorm.Dialector) *gorm.DB {
		db, err := gorm.Open(dialect, &gorm.Config{Logger: logger.Discard, NowFunc: func() time.Time { return f.now }})
		must(t, err)
		conn, err := db.DB()
		must(t, err)
		if dialect.Name() == "sqlite" {
			conn.SetMaxOpenConns(1)
		}
		t.Cleanup(func() { conn.Close() })
		return db
	}
	var db *gorm.DB
	if port := os.Getenv("FLOQEX_TEST_HARNESS_PG_PORT"); port != "" {
		if _, err := strconv.ParseUint(port, 10, 16); err != nil || port == "0" {
			t.Fatal("invalid local PostgreSQL test port")
		}
		dsn := "host=127.0.0.1 user=postgres sslmode=disable dbname=harness_test port=" + port
		admin := open(postgres.Open(dsn))
		schema := fmt.Sprintf("attachment_test_%d", time.Now().UnixNano())
		must(t, admin.Exec("CREATE SCHEMA "+schema).Error)
		t.Cleanup(func() { must(t, admin.Exec("DROP SCHEMA "+schema+" CASCADE").Error) })
		db = open(postgres.Open(dsn + " search_path=" + schema))
	} else {
		db = open(sqlite.Open(":memory:"))
	}
	must(t, db.AutoMigrate(&model.File{}, &model.Ref{}, &model.Import{}, &file_policy.Policy{}, &harness.Run{}, &harness.AgentSession{}, &key.Key{}, &key.WorkflowRun{}))
	p := file_policy.Default()
	must(t, db.Create(&p).Error)
	for _, q := range []string{
		"CREATE TABLE users (id INT PRIMARY KEY, session_version INT, disabled_at TIMESTAMP, must_change_password BOOL)",
		"INSERT INTO users VALUES(20,1,NULL,false),(21,1,NULL,false)",
		"CREATE TABLE workspaces (id INT PRIMARY KEY)",
		"INSERT INTO workspaces VALUES (10)",
		"CREATE TABLE workspace_has_users (id INT, user_id INT,workspace_id INT,role TEXT)",
		"INSERT INTO workspace_has_users VALUES(1,20,10,'owner'),(2,21,10,'member')",
		"CREATE TABLE core_apps (id INT PRIMARY KEY, name TEXT, workspace_id INT,user_id INT,mode TEXT)",
		"INSERT INTO core_apps VALUES(30,'agent',10,20,'harness'),(31,'workflow',10,20,'workflow')",
		"CREATE TABLE core_app_releases (app_id INT, workspace_id INT,mode TEXT,enabled BOOL,version_id INT,override_configs TEXT)",
		"INSERT INTO core_app_releases VALUES(30,10,'harness',true,41,NULL),(31,10,'workflow',true,42,'{}')",
		"CREATE TABLE core_app_versions (id INT PRIMARY KEY,app_id INT,workspace_id INT,mode TEXT)",
		"INSERT INTO core_app_versions VALUES (41,30,10,'harness'),(42,31,10,'workflow')",
		"CREATE TABLE plaza_chat_messages (id INT PRIMARY KEY,conversation_id INT,run_id INT,app_id INT,workspace_id INT,role TEXT)",
	} {
		must(t, db.Exec(q).Error)
	}
	f.db = db
	f.web = a.Scope{WorkspaceID: "10", AppID: "30", Origin: "plaza", ActorID: "20"}
	f.api = a.Scope{WorkspaceID: "10", AppID: "31", Origin: "api", ActorID: "20"}
	f.token = "flq_" + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	must(t, db.Create(&key.Key{ID: "20", IssuerID: "20", WorkspaceID: "10", MembershipID: "1", SessionVersion: 1, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(f.token))), Scopes: []string{apikey.ScopeRun}, AppIDs: []string{"30", "31"}, Enabled: true, Revision: 1}).Error)
	f.ctx = a.WithResources(t.Context(), a.Resources{Objects: f.mem})
	return f
}

func synthetic(n int) []byte {
	im := image.NewRGBA(image.Rect(0, 0, n, 1))
	im.Set(0, 0, color.RGBA{R: byte(n), A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		panic(err)
	}
	return buf.Bytes()
}
func (f *fixture) upload(t *testing.T, s a.Scope, n int) a.Input {
	t.Helper()
	v, err := a.Upload(f.ctx, f.db, s, synthetic(n), "image/png")
	must(t, err)
	if v.Width != n || v.ExpiresAt != f.now.Add(24*time.Hour).UnixMilli() || v.Expired || v.Type != "image" {
		t.Fatal("bad temporary metadata")
	}
	return a.Input{Type: "image", FileID: v.FileID}
}
func (f *fixture) agent(t *testing.T, id int, status string) a.Run {
	t.Helper()
	v := strconv.Itoa(id)
	r := a.Run{Scope: f.web, Kind: "agent", ID: v, VersionID: "41", RoleID: "viewer", ConversationID: "100"}
	must(t, f.db.Create(&harness.Run{ID: v, Scope: harness.Scope{AppID: r.AppID, WorkspaceID: r.WorkspaceID, UserID: r.ActorID}, Origin: r.Origin, Status: status, RequestID: "req-" + v}).Error)
	must(t, f.db.Create(&harness.AgentSession{RunID: v, VersionID: r.VersionID, ConversationID: &r.ConversationID}).Error)
	must(t, f.db.Exec("INSERT INTO plaza_chat_messages VALUES(?,100,?,30,10,'user')", v, v).Error)
	return r
}

func TestImageInputs(t *testing.T) {
	f := setup(t)
	var items a.Inputs
	must(t, json.Unmarshal([]byte(`[{"type":"image","file_id":"file_a"},{"type":"image","url":"https://example.com/a?token=x"}]`), &items))
	if len(items) != 2 {
		t.Fatal("missing images")
	}
	for _, bad := range []string{`null`, `{}`, `[null]`, `[{}]`, `[{"type":"image","url":"data:fake"}]`, `[{"type":"image","url":"http://example.com"}]`, `[{"type":"image","url":"https://user:pw@example.com"}]`, `[{"type":"image","url":"https://example.com:8080"}]`, `[{"type":"image","url":"https://127.0.0.1"}]`, `[{"type":"image","file_id":"a","url":""}]`, `[{"type":"image","file_id":"a","extra":null}]`, `[{"type":"image","file_id":"a","file_id":"b"}]`, `[{"type":"file","url":"https://example.com/a"}]`, `[{"type":"image","file_id":"../path"}]`} {
		if err := json.Unmarshal([]byte(bad), &items); !errors.Is(err, a.ErrInvalid) {
			t.Errorf("invalid input accepted %s: %v", bad, err)
		}
	}
	if err := json.Unmarshal([]byte("["+strings.Repeat(`{"type":"image","file_id":"a"},`, 4)+`{"type":"image","file_id":"b"}]`), &items); a.Status(err) != 413 || !strings.Contains(err.Error(), "[4]") {
		t.Fatal("missing position", err)
	}
	var files a.Inputs
	file := `{"type":"file","file_id":"f"}`
	must(t, json.Unmarshal([]byte("["+strings.Repeat(file+",", a.MaxAttachments-1)+file+"]"), &files))
	if len(files) != a.MaxAttachments {
		t.Fatal("lost valid file entries")
	}
	if err := json.Unmarshal([]byte("["+strings.Repeat(file+",", a.MaxAttachments)+file+"]"), &files); a.Status(err) != 413 {
		t.Fatal("absolute count limit was not enforced during decoding", err)
	}
	if _, err := a.Prepare(f.ctx, f.db, f.web, "", "", items); !errors.Is(err, a.ErrInvalid) && !errors.Is(err, a.ErrDenied) {
		t.Fatal("web import allowed")
	}
	var b bytes.Buffer
	must(t, jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 3, 3)), nil))
	_, err := a.Upload(f.ctx, f.db, f.web, b.Bytes(), "image/jpeg")
	must(t, err)
	webp, err := base64.StdEncoding.DecodeString("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA")
	must(t, err)
	_, err = a.Upload(f.ctx, f.db, f.web, webp, "image/webp")
	must(t, err)
	p := synthetic(3)
	huge := bytes.Clone(p)
	binary.BigEndian.PutUint32(huge[16:], a.MaxPixels+1)
	binary.BigEndian.PutUint32(huge[29:], crc32.ChecksumIEEE(huge[12:29]))
	apng := append(bytes.Clone(p[:33]), []byte{0, 0, 0, 0, 'a', 'c', 'T', 'L', 0, 0, 0, 0}...)
	apng = append(apng, p[33:]...)
	for _, bad := range []struct {
		data []byte
		mime string
		code int
	}{
		{nil, "", 422}, {[]byte("hello"), "image/png", 422}, {p, "image/jpeg", 422}, {p[:len(p)-2], "image/png", 422}, {apng, "image/png", 422}, {huge, "", 413}, {make([]byte, a.MaxBytes+1), "", 413},
	} {
		if _, err := a.Upload(f.ctx, f.db, f.web, bad.data, bad.mime); a.Status(err) != bad.code {
			t.Fatalf("expected %d got %v", bad.code, err)
		}
	}
	t.Setenv("APPENV_CHAT_IMAGES_WORKSPACES", "11")
	if _, err := a.Upload(f.ctx, f.db, f.web, p, ""); !errors.Is(err, a.ErrDenied) {
		t.Fatal("feature gate")
	}
}

func TestBindingsAndHistory(t *testing.T) {
	f := setup(t)
	// Two simultaneous admissions cannot attach the same unbound file to
	// different conversations. The loser must leave no additional references.
	temp := f.upload(t, f.web, 3)
	outcomes := make(chan error, 2)
	for _, id := range []string{"200", "201"} {
		go func() {
			run := a.Run{Scope: f.web, Kind: "agent", ID: id, ConversationID: id}
			outcomes <- f.db.Transaction(func(tx *gorm.DB) error { return a.Bind(tx, run, a.Inputs{temp}) })
		}()
	}
	left, right := <-outcomes, <-outcomes
	if (left == nil) == (right == nil) || !errors.Is(errors.Join(left, right), a.ErrDenied) {
		t.Fatalf("concurrent bind: %v / %v", left, right)
	}
	first := f.agent(t, 101, "succeeded")
	in := a.Inputs{f.upload(t, f.web, 2), f.upload(t, f.web, 1)}
	must(t, f.db.Transaction(func(tx *gorm.DB) error {
		if err := a.Bind(tx, first, in); err != nil {
			return err
		}
		return a.LinkMessage(tx, first, "101")
	}))
	views, err := a.ForMessages(f.db, f.web, []string{"101"})
	must(t, err)
	if len(views["101"]) != 2 || views["101"][0].Width != 2 || views["101"][1].ExpiresAt != f.now.AddDate(0, 0, 30).UnixMilli() {
		t.Fatalf("unexpected message %+v", views)
	}
	second := f.agent(t, 102, "succeeded")
	second.ConversationID = "999"
	if err := a.Bind(f.db, second, in); !errors.Is(err, a.ErrDenied) {
		t.Fatal("cross-conversation reuse")
	}
	impostor := f.web
	impostor.ActorID = "21"
	if _, _, err := a.Preview(f.ctx, f.db, impostor, in[0].FileID); !errors.Is(err, a.ErrDenied) {
		t.Fatal("wrong owner preview")
	}
	wrong := f.web
	wrong.Origin = "debug"
	if _, err := a.Prepare(f.ctx, f.db, wrong, "", "", in); !errors.Is(err, a.ErrDenied) {
		t.Fatal("cross-origin reuse")
	}
	f.agent(t, 103, "failed")
	third := f.agent(t, 104, "running")
	now := a.Inputs{f.upload(t, f.web, 3)}
	must(t, f.db.Model(&file_policy.Policy{}).Where("scope='system'").Update("chat_image_retention_days", 7).Error)
	must(t, a.Bind(f.db, third, now))
	old, err := a.ForRun(f.db, first)
	must(t, err)
	latest, err := a.ForRun(f.db, third)
	must(t, err)
	if len(old) != 2 || len(latest) != 1 || old[0].ExpiresAt != f.now.AddDate(0, 0, 30).UnixMilli() || latest[0].ExpiresAt != f.now.AddDate(0, 0, 7).UnixMilli() {
		t.Fatal("retention changed retroactively")
	}
	if _, err := a.Images(f.ctx, f.db, third, "task", true); !errors.Is(err, a.ErrDenied) {
		t.Fatal("ungranted task")
	}
	must(t, a.Grant(f.db, third, "task"))
	must(t, a.Grant(f.db, third, "task"))
	page, err := a.History(f.db, third, "", 1)
	must(t, err)
	if len(page) != 1 || page[0].Turn != 1 || page[0].Ordinal != 1 {
		t.Fatalf("bad page %#v", page)
	}
	older, err := a.History(f.db, third, page[0].ID, 1)
	must(t, err)
	if len(older) != 1 || older[0].Ordinal != 2 {
		t.Fatalf("bad cursor %#v", older)
	}
	handle := []string{older[0].ID}
	if err := a.SelectHistory(f.db, third, "task", []string{in[0].FileID}, true); err == nil {
		t.Fatal("accepted raw ID")
	}
	if err := a.SelectHistory(f.db, first, "task", handle, true); err == nil {
		t.Fatal("replayed history handle")
	}
	must(t, a.SelectHistory(f.db, third, "task", handle, true))
	must(t, a.SelectHistory(f.db, third, "task", handle, true))
	images, err := a.Images(f.ctx, f.db, third, "task", true)
	must(t, err)
	if len(images) != 2 || images[0].Source != "turn" || images[1].Source != "history:1" || images[1].Ordinal != 2 || !bytes.Equal(images[1].Data, synthetic(1)) {
		t.Fatal("unexpected history selection")
	}
	thief := third
	thief.RoleID = "other"
	if _, err := a.Images(f.ctx, f.db, thief, "task", true); !errors.Is(err, a.ErrDenied) {
		t.Fatal("role escalation")
	}
	if err := a.Grant(f.db, thief, "task"); !errors.Is(err, a.ErrDenied) {
		t.Fatal("reassigned task")
	}
	must(t, f.db.Exec("DELETE FROM workspace_has_users WHERE user_id=20").Error)
	if _, err := a.Images(f.ctx, f.db, third, "task", true); !errors.Is(err, a.ErrDenied) {
		t.Fatal("revocation ignored")
	}
}
