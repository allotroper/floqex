package files_test

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"mime"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/upload_storage"
	"github.com/allotroper/floqex/api/app/models/user"
	"github.com/allotroper/floqex/api/app/models/workspace"
	"github.com/allotroper/floqex/api/app/models/workspace_has_user"
	"github.com/allotroper/floqex/api/app/services/files"
	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/extractor"
	"github.com/allotroper/floqex/api/library/jwt"
	"github.com/allotroper/floqex/api/library/site"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/allotroper/floqex/api/routes"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	wsA       = "9007199254740993"
	wsB       = "9007199254740995"
	first     = "9107199254740993"
	second    = "9107199254740995"
	other     = "9107199254740997"
	pending   = "9107199254740999"
	front     = "/v1/workspace/" + wsA + "/storage/files"
	back      = "/admin/v1/files"
	memberID  = "9207199254740993"
	managerID = "9207199254740995"
	ownerID   = "9207199254740997"
)

type fixture struct {
	router                                  *gin.Engine
	admin, owner, manager, member, original string
}

func setup(t *testing.T) fixture {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("APPENV_DEEPCORE.DISK_DRIVER", "local")
	t.Setenv("APPENV_APP.KEY", rand.Text())
	t.Setenv("APPENV_JWT.EXPIRE_TIME", "60")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	oldDB, oldTZ, oldNode := database.DB, app.Timezone, snowflake.Node
	database.DB, app.Timezone = db, time.UTC
	snowflake.InitSnowflakeNode()
	t.Cleanup(func() { database.DB, app.Timezone, snowflake.Node = oldDB, oldTZ, oldNode; conn.Close() })
	if err := db.Migrator().CreateTable(&workspace.Workspace{}, &user.User{}, &workspace_has_user.WorkspaceHasUser{}, &upload_storage.UploadStorage{}, &site.Settings{}, &site.AdminAccount{}, &site.AdminSession{}); err != nil {
		t.Fatal(err)
	}
	add := func(item any) {
		t.Helper()
		if err := db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	add(&site.Settings{ID: 1, InitializedAt: &now, Revision: 1})
	account := site.AdminAccount{ID: 1, Username: "operator"}
	add(&account)
	token, err := site.IssueSession(db, account)
	if err != nil {
		t.Fatal(err)
	}
	for id, name := range map[string]string{wsA: "First", wsB: "Second"} {
		add(&workspace.Workspace{BaseModel: models.BaseModel{ID: id}, Name: name})
	}
	login := func(id, role string) string {
		if err := db.Session(&gorm.Session{SkipHooks: true}).Create(&user.User{BaseModel: models.BaseModel{ID: id}, Name: role}).Error; err != nil {
			t.Fatal(err)
		}
		add(&workspace_has_user.WorkspaceHasUser{UserId: id, WorkspaceId: wsA, Role: role})
		return jwt.NewJWT().IssueToken(id, role, 0)
	}
	mode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(mode) })
	f := fixture{router: gin.New(), admin: token, owner: login(ownerID, "owner"), manager: login(managerID, "manager"), member: login(memberID, "member"), original: strings.Repeat("sample ", 12000)}
	add(&workspace_has_user.WorkspaceHasUser{UserId: memberID, WorkspaceId: wsB, Role: "owner"})
	if err := os.WriteFile("private-object", []byte(f.original), 0600); err != nil {
		t.Fatal(err)
	}
	secret := "private-upload-field"
	addFile := func(id, ws, uid, kind, name, extension string, hash *string, size int64) {
		add(&upload_storage.UploadStorage{BaseModel: models.BaseModel{ID: id}, WorkspaceId: ws, UserId: &uid, Type: kind, Key: &secret, UploadId: &secret, UploadFile: extractor.UploadFile{
			Name: name, Extension: extension, Hash: hash, Path: "private-object", FileSize: size,
		}})
	}
	addFile(first, wsA, memberID, "datasets", "报告_1.txt", "txt", &secret, int64(len(f.original)))
	addFile(second, wsA, ownerID, "datasets", "备忘.md", "md", &secret, 60)
	addFile(other, wsB, memberID, "datasets", "空间二.txt", "txt", &secret, 8)
	addFile(pending, wsA, memberID, "datasets", "pending.txt", "txt", nil, 10)
	addFile("9107199254741001", wsA, memberID, "image", "avatar.png", "png", &secret, 88)
	routes.RegisterAPIRoutes(f.router)
	return f
}

func (f fixture) call(t *testing.T, token, path, body string, expected int) *httptest.ResponseRecorder {
	t.Helper()
	method := "GET"
	if body != "" {
		method = "PUT"
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != expected {
		t.Fatalf("%s %s: status %d, expected %d", method, path, rec.Code, expected)
	}
	if strings.Contains(rec.Body.String(), "private-") || strings.Contains(rec.Body.String(), `"path"`) || strings.Contains(rec.Body.String(), `"hash"`) {
		t.Fatalf("%s leaked storage metadata", path)
	}
	if expected != 200 && rec.Header().Get("Content-Disposition") != "" {
		t.Fatal("attachment header on failure")
	}
	return rec
}

func (f fixture) page(t *testing.T, token, path string) files.Page {
	t.Helper()
	resp := f.call(t, token, path, "", 200)
	var out struct {
		Status int
		Data   files.Page
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &out); err != nil || out.Status != 0 || out.Data.Items == nil {
		t.Fatalf("invalid file list: %v", err)
	}
	return out.Data
}

func TestFileAccess(t *testing.T) {
	f := setup(t)
	f.call(t, "", back, "", 401)
	f.call(t, f.member, back, "", 401)
	f.call(t, f.admin, front, "", 401)
	f.call(t, f.owner, "/v1/workspace/"+wsB+"/storage/files", "", 403)
	f.call(t, f.member, front+"/invalid/download", "", 404)
	f.call(t, f.member, front+"?per_page=101", "", 422)
	f.call(t, f.admin, back+"?workspace_id=invalid", "", 422)
	got := f.page(t, f.member, front)
	if got.CanManageAll || got.Total != 1 || got.TotalBytes != int64(len(f.original)) || len(got.Items) != 1 || got.Items[0].ID != first || got.Items[0].WorkspaceID != wsA || got.Items[0].UserName != "member" || got.Items[0].UserID != memberID {
		t.Fatal("member must see only own completed dataset uploads")
	}
	for _, token := range []string{f.manager, f.owner} {
		p := f.page(t, token, front+"?page=2&per_page=1")
		if !p.CanManageAll || p.Total != 2 || p.TotalBytes != int64(len(f.original)+60) || len(p.Items) != 1 || p.Items[0].ID != first {
			t.Fatal("incorrect manager pagination or totals")
		}
	}
	for _, q := range []string{"?workspace_id=" + wsB, "?keyword=owner", "?keyword=Second", "?keyword=%25"} {
		if p := f.page(t, f.member, front+q); p.Total != 0 || p.TotalBytes != 0 || len(p.Items) != 0 {
			t.Errorf("unexpected rows with %s", q)
		}
	}
	if p := f.page(t, f.admin, back); p.Total != 3 || p.TotalBytes != int64(len(f.original)+68) {
		t.Fatal("incorrect admin scope")
	}
	if p := f.page(t, f.admin, back+"?workspace_id="+wsA+"&extension=.TXT&keyword=_"); p.Total != 1 || p.Items[0].WorkspaceName != "First" {
		t.Fatal("filters incorrect")
	}
	if p := f.page(t, f.admin, back+"?keyword=sECOND"); p.Total != 1 || p.Items[0].ID != other {
		t.Fatal("workspace search failed")
	}
	if p := f.page(t, f.admin, back+"/workspaces?keyword=first"); p.Total != 1 || p.Items[0].ID != wsA {
		t.Fatal("admin workspace filter failed")
	}
	for _, id := range []string{second, other, pending} {
		f.call(t, f.member, front+"/"+id+"/download", "", 404)
		f.call(t, f.member, front+"/"+id+"/name", `{"name":"bad.txt"}`, 404)
		f.call(t, f.member, front+"/"+id+"/archive", `{"archived":true}`, 404)
	}
	f.call(t, f.owner, front+"/"+other+"/download", "", 404)
	f.call(t, f.admin, back+"/"+pending+"/download", "", 404)
	scope, err := files.Workspace(database.DB, wsA, managerID)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Exec("UPDATE workspace_has_users SET role = 'member' WHERE user_id = ?", managerID).Error; err != nil {
		t.Fatal(err)
	}
	if err := scope.Archive(first, true); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatal("revoked permission used for update")
	}
	if p := f.page(t, f.admin, back); p.Total != 3 || p.Items[0].Name != "空间二.txt" {
		t.Fatal("unscoped mutation persisted")
	}
	if err := database.DB.Model(&user.User{}).Where("id = ?", memberID).UpdateColumn("must_change_password", true).Error; err != nil {
		t.Fatal(err)
	}
	f.call(t, f.member, front+"/"+first+"/download", "", 403)
	account := database.DB.Model(&site.AdminAccount{ID: 1})
	if err := account.UpdateColumn("must_change_password", true).Error; err != nil {
		t.Fatal(err)
	}
	f.call(t, f.admin, back+"/"+first+"/download", "", 403)
	if err := account.UpdateColumn("must_change_password", false).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Model(&site.Settings{ID: 1}).UpdateColumn("initialized_at", nil).Error; err != nil {
		t.Fatal(err)
	}
	f.call(t, f.admin, back, "", 403)
	f.call(t, f.admin, back+"/workspaces", "", 403)
}

func TestFileManagement(t *testing.T) {
	f := setup(t)
	file := front + "/" + first
	for _, input := range []string{`{}`, `{"name":"..\\bad.txt"}`, `{"name":"sub/file.txt"}`, `{"name":"no.pdf"}`, `{"name":".txt"}`, `{"name":"one\ntwo.txt"}`, `{"name":"\tbad.txt"}`} {
		f.call(t, f.member, file+"/name", input, 422)
	}
	f.call(t, f.manager, file+"/name", `{"name":"新名称.TXT","workspace_id":"other","path":"forged"}`, 200)
	for _, r := range []*httptest.ResponseRecorder{f.call(t, f.member, file+"/download", "", 200), f.call(t, f.admin, back+"/"+first+"/download", "", 200)} {
		kind, params, err := mime.ParseMediaType(r.Header().Get("Content-Disposition"))
		if err != nil || kind != "attachment" || params["filename"] != "新名称.TXT" || r.Header().Get("Content-Type") != "application/octet-stream" || r.Header().Get("Cache-Control") != "no-store" || r.Header().Get("X-Content-Type-Options") != "nosniff" || r.Header().Get("Content-Length") != strconv.Itoa(len(f.original)) || r.Body.String() != f.original {
			t.Fatal("unsafe attachment or partial download")
		}
	}
	f.call(t, f.member, file+"/archive", `{}`, 422)
	f.call(t, f.member, file+"/archive", `{"archived":true}`, 200)
	if p := f.page(t, f.member, front); p.Total != 0 {
		t.Fatal("archived file visible in active files")
	}
	if p := f.page(t, f.owner, front+"?archived=true"); p.Total != 1 || !p.Items[0].Archived || p.Items[0].Name != "新名称.TXT" {
		t.Fatal("archived file not found")
	}
	f.call(t, f.admin, back+"/"+first+"/download", "", 404)
	f.call(t, f.member, file+"/name", `{"name":"blocked.txt"}`, 404)
	f.call(t, f.admin, back+"/"+first+"/archive", `{"archived":false}`, 200)
	f.call(t, f.admin, back+"/"+first+"/name", `{"name":"restored.txt"}`, 200)
	if p := f.page(t, f.member, front); p.Total != 1 || p.Items[0].Name != "restored.txt" || p.Items[0].Archived {
		t.Fatal("restore failed")
	}
	if got := f.call(t, f.member, file+"/download", "", 200); got.Body.String() != f.original {
		t.Fatal("archiving changed source bytes")
	}
	if err := os.Remove("private-object"); err != nil {
		t.Fatal(err)
	}
	f.call(t, f.member, file+"/download", "", 500)
}
