package files_test

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"mime"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/attachment"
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
	"gorm.io/driver/postgres"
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
	open := func(dialect gorm.Dialector) *gorm.DB {
		t.Helper()
		db, err := gorm.Open(dialect, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		if err != nil {
			t.Fatal(err)
		}
		conn, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		conn.SetMaxOpenConns(1)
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
		schema := "admin_files_test_" + strings.ToLower(rand.Text())
		if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
				t.Error(err)
			}
		})
		db = open(postgres.Open(dsn + " search_path=" + schema))
	} else {
		db = open(sqlite.Open(":memory:"))
	}
	oldDB, oldTZ, oldNode := database.DB, app.Timezone, snowflake.Node
	database.DB, app.Timezone = db, time.UTC
	snowflake.InitSnowflakeNode()
	t.Cleanup(func() { database.DB, app.Timezone, snowflake.Node = oldDB, oldTZ, oldNode })
	if err := db.Migrator().CreateTable(&workspace.Workspace{}, &user.User{}, &workspace_has_user.WorkspaceHasUser{}, &upload_storage.UploadStorage{}, &attachment.File{}, &site.Settings{}, &site.AdminAccount{}, &site.AdminSession{}); err != nil {
		t.Fatal(err)
	}
	if db.Dialector.Name() == "postgres" {
		// The original migrations define these IDs as bigint. The Go
		// models hold strings to preserve IDs across JSON boundaries.
		for _, table := range []string{"workspace_has_users", "upload_storages"} {
			if err := db.Exec("ALTER TABLE " + table + " ALTER COLUMN workspace_id TYPE bigint USING workspace_id::bigint, ALTER COLUMN user_id TYPE bigint USING user_id::bigint").Error; err != nil {
				t.Fatal(err)
			}
		}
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

func TestAdminChatAttachments(t *testing.T) {
	f := setup(t)
	// Interleave both tables' numeric IDs so pagination must happen after merging.
	const (
		jpgID  = "9107199254740992"
		docID  = "9107199254740994"
		pngID  = second // A dataset with this numeric ID must stay independently addressable.
		webpID = "9107199254740998"
		keyID  = "9307199254740999"
	)
	now := time.Now().UTC().Truncate(time.Second)
	created, expires := now.Add(-time.Hour), now.Add(time.Hour)
	image := func(id, mimeType, origin, workspaceID, actorID, status string, size int64) attachment.File {
		return attachment.File{
			ID: id, WorkspaceID: workspaceID, AppID: "51", ActorKind: "user", ActorID: actorID, Origin: origin,
			Kind: "image", MimeType: mimeType, SizeBytes: size, Width: 1, Height: 1,
			Status: status, CreatedAt: created, ExpiresAt: expires,
		}
	}
	apiImage := image(pngID, "image/png", "api", wsA, keyID, attachment.Pending, 17)
	apiImage.ActorKind = "key"
	rows := []attachment.File{
		image(jpgID, "image/jpeg", "debug", wsA, ownerID, attachment.Bound, 11),
		{ID: docID, WorkspaceID: wsA, AppID: "51", ActorKind: "user", ActorID: memberID, Origin: "plaza",
			Kind: "document", MimeType: "application/octet-stream", Name: "合同_2026.pdf", SizeBytes: 13, TextBytes: 8,
			Status: attachment.Bound, CreatedAt: created, ExpiresAt: expires},
		apiImage,
		image(webpID, "image/webp", "plaza", wsB, memberID, attachment.Pending, 19),
	}
	const renamedDocID = "9107199254741010"
	renamedDoc := rows[1]
	renamedDoc.ID, renamedDoc.Name, renamedDoc.Status = renamedDocID, "备份.PDF", attachment.Pending
	renamedDoc.ExpiresAt = expires.Add(time.Hour)
	duplicateImage := rows[0]
	duplicateImage.ID, duplicateImage.Status = "9107199254741011", attachment.Pending
	duplicateImage.ExpiresAt = expires.Add(time.Hour)
	rows = append(rows, renamedDoc, duplicateImage)
	expired := now.Add(-time.Minute)
	excluded := []struct {
		status  string
		expires time.Time
		deleted *time.Time
	}{
		{attachment.Writing, expires, nil}, {attachment.Deleting, expires, nil}, {attachment.Deleted, expires, nil},
		{attachment.Pending, expired, nil}, {attachment.Bound, expired, nil}, {attachment.Bound, expires, &now},
	}
	for i, hidden := range excluded {
		row := image(strconv.Itoa(101+i), "image/png", "plaza", wsA, memberID, hidden.status, 101)
		row.ExpiresAt, row.DeletedAt = hidden.expires, hidden.deleted
		rows = append(rows, row)
	}
	for i := range rows {
		rows[i].FileID = "private-file-" + rows[i].ID
		rows[i].ObjectKey = "private-path/" + rows[i].ID
		rows[i].SHA256 = "private-digest"
	}
	if err := database.DB.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	check := func(token, path string, total, bytes int64, ids ...string) files.Page {
		t.Helper()
		page := f.page(t, token, path)
		if page.Total != total || page.TotalBytes != bytes || len(page.Items) != len(ids) {
			t.Fatalf("%s: got total=%d bytes=%d rows=%d, want %d/%d/%d", path, page.Total, page.TotalBytes, len(page.Items), total, bytes, len(ids))
		}
		for i, id := range ids {
			if page.Items[i].ID != id {
				t.Fatalf("%s: incorrect file at index %d", path, i)
			}
		}
		return page
	}
	totalBytes := int64(len(f.original)) + 68 + 60
	all := check(f.admin, back, 7, totalBytes, "chat_"+webpID, other, second, "chat_"+pngID, "chat_"+docID, first, "chat_"+jpgID)
	check(f.admin, back+"?page=2&per_page=2", 7, totalBytes, second, "chat_"+pngID)
	check(f.admin, back+"?type=datasets", 3, totalBytes-60, other, second, first)
	check(f.admin, back+"?type=image", 3, 47, "chat_"+webpID, "chat_"+pngID, "chat_"+jpgID)
	check(f.admin, back+"?type=image&page=2&per_page=2", 3, 47, "chat_"+jpgID)
	check(f.admin, back+"?type=image&workspace_id="+wsA+"&extension=.JPG", 1, 11, "chat_"+jpgID)
	check(f.admin, back+"?type=image&keyword=second", 1, 19, "chat_"+webpID)
	check(f.admin, back+"?keyword=API+Key", 1, 17, "chat_"+pngID)
	check(f.admin, back+"?keyword="+url.QueryEscape("对话图片-"+pngID), 1, 17, "chat_"+pngID)
	check(f.admin, back+"?type=document", 1, 13, "chat_"+docID)
	check(f.admin, back+"?keyword="+url.QueryEscape("合同_2026")+"&extension=.PDF", 1, 13, "chat_"+docID)
	alias := check(f.admin, back+"?keyword="+url.QueryEscape("备份")+"&extension=.PDF", 1, 13, "chat_"+renamedDocID).Items[0]
	if alias.Name != renamedDoc.Name || alias.Status != attachment.Bound || alias.ExpiresAt == nil || !alias.ExpiresAt.Equal(renamedDoc.ExpiresAt) {
		t.Fatal("search by an alternate name lost the attachment's status or retention")
	}
	check(f.admin, back+"?type=document&workspace_id="+wsB, 0, 0)
	check(f.admin, back+"?type=document&page=2&per_page=1", 1, 13)
	f.call(t, f.admin, back+"?type=api", "", 422)

	// Check unmapped fields on the wire, too.
	raw := f.call(t, f.admin, back, "", 200).Body.String()
	for _, secret := range []string{keyID, `"file_id"`, `"object_key"`, `"actor_id"`, `"sha256"`, `"upload_id"`, `"key"`} {
		if strings.Contains(raw, secret) {
			t.Fatal("admin file list exposed attachment handles or credentials")
		}
	}
	display := map[string]struct{ kind, extension, origin, status, userID, userName string }{
		"chat_" + jpgID:  {"image", "jpg", "debug", attachment.Bound, ownerID, "owner"},
		"chat_" + docID:  {"document", "pdf", "plaza", attachment.Bound, memberID, "member"},
		"chat_" + pngID:  {"image", "png", "api", attachment.Pending, "", "API Key"},
		"chat_" + webpID: {"image", "webp", "plaza", attachment.Pending, memberID, "member"},
	}
	for _, item := range all.Items {
		if !strings.HasPrefix(item.ID, "chat_") {
			if item.Type != "datasets" || item.ExpiresAt != nil {
				t.Fatal("incorrect dataset metadata")
			}
			continue
		}
		expectedExpiry := expires
		if item.ID == "chat_"+jpgID || item.ID == "chat_"+docID {
			expectedExpiry = expires.Add(time.Hour)
		}
		if item.Archived || item.ExpiresAt == nil || !item.ExpiresAt.Equal(expectedExpiry) || item.CreatedAt == nil || !item.CreatedAt.Equal(created) {
			t.Fatalf("incorrect chat dates or archive state for %s", item.ID)
		}
		workspaceID, workspaceName := wsA, "First"
		if item.ID == "chat_"+webpID {
			workspaceID, workspaceName = wsB, "Second"
		}
		if item.WorkspaceID != workspaceID || item.WorkspaceName != workspaceName {
			t.Fatalf("incorrect workspace for %s", item.ID)
		}
		expected := display[item.ID]
		name := "对话图片-" + strings.TrimPrefix(item.ID, "chat_") + "." + expected.extension
		if expected.kind == "document" {
			name = "合同_2026.pdf"
		}
		if item.Type != expected.kind || item.Extension != expected.extension || item.Name != name || item.Origin != expected.origin ||
			item.Status != expected.status || item.UserID != expected.userID || item.UserName != expected.userName {
			t.Fatalf("incorrect admin display fields for %s", item.ID)
		}
	}

	check(f.member, front, 1, int64(len(f.original)), first)
	check(f.owner, front, 2, int64(len(f.original)+60), second, first)
	check(f.owner, front+"?type=image", 0, 0)
	check(f.member, front+"?type=document", 0, 0)
	for _, access := range []struct{ token, path string }{{f.admin, back}, {f.owner, front}} {
		for _, id := range []string{docID, pngID} {
			path := access.path + "/chat_" + id
			f.call(t, access.token, path+"/download", "", 404)
			f.call(t, access.token, path+"/name", `{"name":"renamed.pdf"}`, 404)
			f.call(t, access.token, path+"/archive", `{"archived":true}`, 404)
		}
	}
	f.call(t, f.admin, back+"/"+second+"/archive", `{"archived":true}`, 200)
	archived := check(f.admin, back+"?archived=true", 1, 60, second).Items[0]
	if !archived.Archived || archived.Type != "datasets" || archived.ExpiresAt != nil || archived.Name != "备忘.md" {
		t.Fatal("archived dataset confused with chat image sharing its numeric ID")
	}
	check(f.admin, back+"?archived=true&type=image", 0, 0)
	check(f.admin, back+"?archived=true&type=document", 0, 0)
	check(f.admin, back+"?type=image&extension=png", 1, 17, "chat_"+pngID)
	check(f.admin, back+"?type=document&keyword="+url.QueryEscape("合同_2026"), 1, 13, "chat_"+docID)

	// A match requires both identical bytes and the same access and format scope.
	var separate []attachment.File
	for i, change := range []func(*attachment.File){
		func(row *attachment.File) { row.WorkspaceID = wsB },
		func(row *attachment.File) { row.AppID = "52" },
		func(row *attachment.File) { row.Origin = "plaza" },
		func(row *attachment.File) { row.ActorID = memberID },
		func(row *attachment.File) { row.SizeBytes++ },
		func(row *attachment.File) { row.SHA256 = "another-digest" },
	} {
		row := rows[0]
		change(&row)
		row.ID = strconv.Itoa(710 + i)
		row.FileID = "separate-file-" + row.ID
		row.ObjectKey = "separate-object/" + row.ID
		separate = append(separate, row)
	}
	otherFormat := rows[1]
	otherFormat.ID, otherFormat.FileID, otherFormat.ObjectKey = "720", "separate-file-720", "separate-object/720"
	otherFormat.Name = "合同_2026.txt"
	generic := otherFormat
	generic.Kind, generic.Name, generic.ID, generic.FileID, generic.ObjectKey, generic.TextBytes = "file", "report.json", "721", "separate-file-721", "separate-object/721", 0
	separate = append(separate, otherFormat, generic)
	if err := database.DB.Create(&separate).Error; err != nil {
		t.Fatal(err)
	}
	check(f.admin, back+"?type=file&extension=json", 1, 13, "chat_721")
	check(f.member, front+"?type=file", 0, 0)
	check(f.admin, back+"?type=image&extension=jpg", 7, 78, "chat_"+jpgID, "chat_715", "chat_714", "chat_713", "chat_712", "chat_711", "chat_710")
	check(f.admin, back+"?type=document&keyword="+url.QueryEscape("合同_2026"), 2, 26, "chat_"+docID, "chat_720")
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
