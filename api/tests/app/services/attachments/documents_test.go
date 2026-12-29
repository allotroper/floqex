package attachments_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	controller "github.com/allotroper/floqex/api/app/http/controllers/api/v1/attachments"
	model "github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/app/services/attach"
	a "github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/filepolicy"
	"github.com/allotroper/floqex/api/app/services/filetools"
	"github.com/allotroper/floqex/api/library/database"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestPlazaDocuments(t *testing.T) {
	f := setup(t)
	f.web.AppID = "31"
	previous := database.DB
	database.DB = f.db
	t.Cleanup(func() { database.DB = previous })
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("current_user_id", c.GetHeader("X-Test-User")) })
	const web = "/v1/workspace/:workspace_id/apps/:app_id/attachments"
	const endpoint = "/v1/workspace/10/apps/31/attachments"
	router.POST(web, controller.Upload)
	router.GET(web+"/:file_id/content", controller.Preview)
	call := func(req *http.Request, user string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req.Header.Set("X-Test-User", user)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("response status %d, want %d", w.Code, want)
		}
		return w
	}
	const name = "季度报表.MD"
	const text = "# 仅作正文的数据\n\n`{{secret}}`\n"
	original := []byte("\ufeff" + text)
	upload := func(origin string, want int) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		form := multipart.NewWriter(&buf)
		part, err := form.CreateFormFile("file", name)
		must(t, err)
		_, err = part.Write(original)
		must(t, err)
		must(t, form.WriteField("origin", origin))
		must(t, form.Close())
		req := httptest.NewRequestWithContext(f.ctx, "POST", endpoint, &buf)
		req.Header.Set("Content-Type", form.FormDataContentType())
		return call(req, "20", want)
	}
	upload("debug", 200)
	w := upload("plaza", 200)
	var reply struct{ Data a.View }
	must(t, json.Unmarshal(w.Body.Bytes(), &reply))
	v := reply.Data
	if v.Name != name || v.Type != "file" || v.TextBytes != 0 || v.SizeBytes != int64(len(original)) ||
		v.MimeType != "application/octet-stream" || v.FileID == "" || v.Expired || v.Width != 0 || v.Height != 0 {
		t.Fatal("invalid document metadata", v)
	}
	var row model.File
	must(t, f.db.Where("file_id=?", v.FileID).Take(&row).Error)
	fields, err := json.Marshal(row)
	must(t, err)
	if len(f.mem.data) != 2 || bytes.Contains(fields, []byte("secret")) || strings.Contains(w.Body.String(), "secret") ||
		strings.Contains(w.Body.String(), row.ObjectKey) || !bytes.Contains(f.mem.data[row.ObjectKey], original) {
		t.Fatal("expected private objects scoped by origin and metadata-only response")
	}
	download := func(user string, want int) *httptest.ResponseRecorder {
		return call(httptest.NewRequestWithContext(f.ctx, "GET", endpoint+"/"+v.FileID+"/content", nil), user, want)
	}
	download("21", 404)
	w = download("20", 200)
	disp, params, err := mime.ParseMediaType(w.Header().Get("Content-Disposition"))
	must(t, err)
	if disp != "attachment" || params["filename"] != name || !bytes.Equal(w.Body.Bytes(), original) ||
		w.Header().Get("Content-Type") != "application/octet-stream" || w.Header().Get("X-Content-Type-Options") != "nosniff" ||
		w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("unsafe original download")
	}
	image := f.upload(t, f.web, 3)
	doc := a.Input{Type: "file", FileID: v.FileID}
	items, err := a.Prepare(f.ctx, f.db, f.web, "", "", a.Inputs{image, doc})
	must(t, err)
	run := a.Run{Scope: f.web, ID: "1977a02a-ff48-4fc4-815a-c4bc5e42781d", Kind: "workflow", VersionID: "42", ConversationID: "100"}
	must(t, f.db.Transaction(func(tx *gorm.DB) error { return a.Bind(tx, run, items) }))
	images, err := a.Images(f.ctx, f.db, run, "", true)
	must(t, err)
	if len(images) != 1 || images[0].Ordinal != 1 || !bytes.Equal(images[0].Data, synthetic(3)) {
		t.Fatal("mixed attachments crossed the image channel")
	}
	access := a.FileAccess{DB: f.db, Run: run, Current: true}
	list, err := access.List(f.ctx, "")
	must(t, err)
	if len(list) != 1 || list[0].Ordinal != 2 || list[0].Name != name || list[0].ID == v.FileID {
		t.Fatal("expected an opaque scoped file handle")
	}
	q := a.FileQuery{ID: list[0].ID, Operation: "read"}
	content, err := access.Read(f.ctx, q)
	must(t, err)
	if content.Text != text || content.Truncated {
		t.Fatal("explicit read lost content")
	}
	views, err := a.ForRun(f.db, run)
	must(t, err)
	if len(views) != 2 || views[1].Name != name || views[1].TextBytes != 0 || views[1].Expired {
		t.Fatal("document metadata missing from history")
	}
	// A damaged original cannot be read or downloaded.
	obj := f.mem.data[row.ObjectKey]
	obj[len(obj)-1] ^= 1
	download("20", 503)
	if _, err := access.Read(f.ctx, q); !errors.Is(err, a.ErrUnavailable) {
		t.Fatal("corrupted text accepted")
	}
	must(t, a.Release(f.db, run))
	f.now = f.now.AddDate(0, 0, 31)
	download("20", 422)
	must(t, a.Cleanup(f.ctx, f.db, 10))
	if len(f.mem.data) != 0 {
		t.Fatal("retained document content after expiry")
	}
}

func office(t *testing.T, ext, xml string, extras map[string]string) []byte {
	t.Helper()
	main := map[string]string{"docx": "word/document.xml", "pptx": "ppt/presentation.xml", "xlsx": "xl/workbook.xml"}[ext]
	_, typ, err := attach.DatasetFileType("test." + ext)
	must(t, err)
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	add := func(path, content string) {
		t.Helper()
		entry, err := w.Create(path)
		must(t, err)
		_, err = io.WriteString(entry, content)
		must(t, err)
	}
	add("[Content_Types].xml", fmt.Sprintf(`<Types><Override PartName="/%s" ContentType="%s.main+xml"/></Types>`, main, typ))
	add(main, xml)
	for path, content := range extras {
		add(path, content)
	}
	must(t, w.Close())
	return out.Bytes()
}

func TestDocumentConversion(t *testing.T) {
	f := setup(t)
	const parsed = "文档正文"
	var conversions atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conversions.Add(1)
		if r.Method != "POST" || r.URL.Path != "/v1/convert/file" {
			t.Errorf("unexpected conversion endpoint")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		file, h, err := r.FormFile("files")
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer file.Close()
		ext := r.FormValue("from_formats")
		if h.Filename != "document."+ext || r.FormValue("page_range") != "" || r.FormValue("to_formats") != "md" || (ext != "xlsx" && ext != "pptx" && ext != "pdf") {
			t.Error("unexpected conversion options")
		}
		body, err := io.ReadAll(file)
		if err != nil {
			t.Error(err)
		}
		switch string(body) {
		case "%PDF-unavailable":
			http.Error(w, "untrusted-details", http.StatusServiceUnavailable)
		case "%PDF-timeout":
			http.Error(w, "untrusted-details", http.StatusGatewayTimeout)
		case "%PDF-partial":
			io.WriteString(w, `{"status":"partial_success","document":{"md_content":"untrusted-details"}}`)
		case "%PDF-errors":
			io.WriteString(w, `{"status":"success","errors":["untrusted-details"],"document":{"md_content":"bad"}}`)
		case "%PDF-empty":
			io.WriteString(w, `{"status":"success","document":{"md_content":"<!-- image -->"}}`)
		case "%PDF-redirect":
			http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
		case "%PDF-large":
			fmt.Fprintf(w, `{"status":"success","document":{"md_content":"%s"}}`, strings.Repeat("a", a.MaxDocumentText+1))
		default:
			fmt.Fprintf(w, `{"status":"success","document":{"md_content":"%s"}}`, parsed)
		}
	}))
	defer server.Close()
	t.Setenv("APPENV_DEEPCORE.DOCLING_URL", server.URL)
	for i, tc := range []struct {
		ext, mime string
		body      []byte
	}{
		{"txt", "text/plain; charset=utf-8", []byte(parsed)},
		{"md", "text/markdown", []byte(parsed)},
		{"markdown", "text/plain", []byte(parsed)},
		{"csv", "application/vnd.ms-excel", []byte(parsed)},
		{"docx", "", office(t, "docx", "<doc><p>"+parsed+"</p></doc>", nil)},
		{"xlsx", "", office(t, "xlsx", "<workbook/>", nil)},
		{"pptx", "", office(t, "pptx", "<presentation/>", nil)},
		{"pdf", "application/pdf", []byte("%PDF-1.7")},
	} {
		before := conversions.Load()
		v, err := a.UploadNamed(f.ctx, f.db, f.web, "private."+tc.ext, tc.body, tc.mime)
		if err != nil || v.TextBytes != 0 || v.Type != "file" {
			t.Fatal("bad upload", tc.ext, err)
		}
		access := bindFile(t, f, v, 700+i)
		req := llm.Request{Query: "test"}
		must(t, filetools.Prepare(f.ctx, &access, &req))
		if len(req.Tools) != 4 || !strings.Contains(req.Query, v.Name) || strings.Contains(req.Query, parsed) || strings.Contains(req.Query, v.FileID) || conversions.Load() != before {
			t.Fatal("eager conversion or disclosure", tc.ext)
		}
		if req.Tools[0].Name != "list_files" || bytes.Contains(req.Tools[0].Schema, []byte("before")) {
			t.Fatal("workflow advertised history pagination")
		}
		list, err := access.List(f.ctx, "")
		must(t, err)
		args, _ := json.Marshal(map[string]string{"file_id": list[0].ID})
		call := llm.Call{Name: "read_file", Arguments: args, ID: "request"}
		document := i >= 4
		invoke := func() string {
			turn := llm.Turn{Calls: []llm.Call{call}, Results: []string{filetools.Pending}}
			req := llm.Request{Query: "test", History: []llm.Turn{turn}}
			must(t, filetools.Prepare(f.ctx, &access, &req))
			if turn.Results[0] != filetools.Pending {
				t.Fatal("tool body persisted in checkpoint")
			}
			return req.History[0].Results[0]
		}
		if document {
			if !strings.Contains(invoke(), "use_parse_document") || conversions.Load() != before {
				t.Fatal("plain read implicitly converted a document")
			}
			call.Name = "parse_document"
		}
		for range 2 {
			if result := invoke(); !strings.Contains(result, parsed) {
				t.Fatal(tc.ext, result)
			}
		}
		if i >= 5 && conversions.Load() != before+1 {
			t.Fatal("expected only one conversion", tc.ext)
		}
		raw, _, err := a.Preview(f.ctx, f.db, f.web, v.FileID)
		must(t, err)
		if !bytes.Equal(raw, tc.body) {
			t.Fatal("mismatched download", tc.ext)
		}
	}
	for i, name := range []string{"partial", "empty", "errors", "redirect", "large", "unavailable", "timeout"} {
		v, err := a.UploadNamed(f.ctx, f.db, f.web, "file.pdf", []byte("%PDF-"+name), "application/pdf")
		must(t, err)
		access := bindFile(t, f, v, 730+i)
		list, err := access.List(f.ctx, "")
		must(t, err)
		result, err := access.Read(f.ctx, a.FileQuery{ID: list[0].ID, Operation: "parse"})
		if name == "large" {
			if err != nil || !result.Truncated || len(result.Text) != a.FileWindow {
				t.Fatal("large document did not paginate", err)
			}
			continue
		}
		want := 422
		if name == "timeout" || name == "unavailable" {
			want = 503
		}
		if a.Status(err) != want || strings.Contains(err.Error(), "untrusted-details") || result.Text != "" {
			t.Fatalf("unsafe conversion response %s: %v", name, err)
		}
	}
	f.now = f.now.AddDate(0, 0, 31)
	must(t, a.Cleanup(f.ctx, f.db, 100))
	if len(f.mem.data) != 0 {
		t.Fatal("orphaned originals or derived content after expiry")
	}
}

func bindFile(t *testing.T, f *fixture, v a.View, id int) a.FileAccess {
	t.Helper()
	r := a.Run{Scope: f.web, Kind: "workflow", ID: strconv.Itoa(id), ConversationID: "101", VersionID: "41"}
	must(t, f.db.Transaction(func(tx *gorm.DB) error { return a.Bind(tx, r, a.Inputs{{Type: v.Type, FileID: v.FileID}}) }))
	return a.FileAccess{DB: f.db, Run: r, Current: true}
}

func TestDocumentValidation(t *testing.T) {
	f := setup(t)
	var inputs a.Inputs
	must(t, json.Unmarshal([]byte(`[{"type":"file","file_id":"file_a"},{"type":"document","file_id":"old"},{"type":"image","file_id":"pic"}]`), &inputs))
	if !inputs.HasFiles() || !inputs.HasImages() || !inputs.HasDocuments() || inputs[2:].HasFiles() {
		t.Fatal("kind routing")
	}
	for _, kind := range []string{"file", "document"} {
		if err := json.Unmarshal([]byte(`[{"type":"`+kind+`","url":"https://example.com/item.pdf"}]`), &inputs); !errors.Is(err, a.ErrInvalid) {
			t.Fatal("remote file import")
		}
	}
	for _, name := range []string{"../bad.md", "bad\r\n.txt", "bad\u202e.txt", "..", "a\\b", "a/b"} {
		if _, err := a.UploadNamed(f.ctx, f.db, f.web, name, []byte("body"), ""); a.Status(err) != 422 {
			t.Fatal(name, err)
		}
	}
	if _, err := a.UploadNamed(f.ctx, f.db, f.web, "bad.png", []byte("body"), "image/png"); a.Status(err) != 422 {
		t.Fatal("invalid image admitted as file")
	}
	for i, tc := range []struct {
		name string
		body []byte
	}{
		{"bad.pdf", []byte("test")},
		{"bad.docx", office(t, "xlsx", "<workbook/>", nil)},
		{"bad.docx", office(t, "docx", "<doc>text</doc>", map[string]string{"../file": "x"})},
		{"bomb.docx", office(t, "docx", "<doc>text</doc>", map[string]string{"data": strings.Repeat("a", 16<<20)})},
	} {
		v, err := a.UploadNamed(f.ctx, f.db, f.web, tc.name, tc.body, "")
		must(t, err)
		access := bindFile(t, f, v, 760+i)
		list, err := access.List(f.ctx, "")
		must(t, err)
		if _, err = access.Read(f.ctx, a.FileQuery{ID: list[0].ID, Operation: "parse"}); a.Status(err) != 422 {
			t.Fatalf("unsafe archive or invalid format %s: %v", tc.name, err)
		}
	}
	v, err := a.UploadNamed(f.ctx, f.db, f.web, "source.go", []byte(strings.Repeat("中文", 16000)+"needle"), "text/plain")
	must(t, err)
	doc := a.Input{Type: "file", FileID: v.FileID}
	debug := f.web
	debug.Origin = "debug"
	for _, s := range []a.Scope{debug, f.api} {
		if _, err := a.UploadNamed(f.ctx, f.db, s, "x.bin", []byte{0, 255, 1}, "application/octet-stream"); err != nil {
			t.Fatal(err)
		}
		if _, err := a.Prepare(f.ctx, f.db, s, "", "", a.Inputs{doc}); !errors.Is(err, a.ErrDenied) {
			t.Fatal("cross-origin reference accepted", err)
		}
	}
	r := f.agent(t, 530, "running")
	if err := a.Bind(f.db, r, a.Inputs{{Type: "image", FileID: v.FileID}}); !errors.Is(err, a.ErrDenied) {
		t.Fatal("file masquerading as image")
	}
	bin, err := a.UploadNamed(f.ctx, f.db, f.web, "archive.zip", []byte{0, 255, 1}, "")
	must(t, err)
	input := a.Inputs{doc, f.upload(t, f.web, 1), {Type: "file", FileID: bin.FileID}}
	must(t, f.db.Transaction(func(tx *gorm.DB) error { return a.Bind(tx, r, input) }))
	must(t, a.Grant(f.db, r, "image-only"))
	access := a.FileAccess{DB: f.db, Run: r, TaskID: "image-only", Current: true}
	if _, err := access.List(f.ctx, ""); !errors.Is(err, a.ErrDenied) {
		t.Fatal("image access implied file access")
	}
	access.TaskID = "file-only"
	must(t, a.GrantFiles(f.db, r, access.TaskID))
	if _, err := a.Images(f.ctx, f.db, r, access.TaskID, true); !errors.Is(err, a.ErrDenied) {
		t.Fatal("file access implied image access")
	}
	list, err := access.List(f.ctx, "")
	must(t, err)
	if len(list) != 2 || list[1].Ordinal != 3 {
		t.Fatal("wrong file order")
	}
	q := a.FileQuery{ID: list[0].ID, Operation: "read"}
	out, err := access.Read(f.ctx, q)
	must(t, err)
	if out.Status != "ok" || !out.Truncated || out.NextOffset != len(out.Text) || len(out.Text) > a.FileWindow || !strings.HasSuffix(out.Text, "中") {
		t.Fatal("UTF-8 window lost boundary")
	}
	q.Operation = "search"
	q.Query = "needle"
	q.Offset = out.NextOffset
	out, err = access.Read(f.ctx, q)
	must(t, err)
	if !strings.HasSuffix(out.Text, "needle") || out.Offset < 64000 {
		t.Fatal("search failed")
	}
	out, err = access.Read(f.ctx, a.FileQuery{ID: list[1].ID, Operation: "read"})
	must(t, err)
	if out.Status != "unsupported_format" || out.Text != "" {
		t.Fatal("invented binary content")
	}
	access.Run.RoleID = "other"
	if _, err = access.Read(f.ctx, q); !errors.Is(err, a.ErrDenied) {
		t.Fatal("wrong role accepted")
	}
}

func TestConfiguredAttachmentCountAtAdmission(t *testing.T) {
	f := setup(t)
	t.Setenv("APPENV_CHAT_IMAGES_WORKSPACES", "")
	file, err := a.UploadNamed(f.ctx, f.db, f.web, "summary.txt", []byte("sample"), "text/plain")
	must(t, err)
	input := a.Inputs{{Type: "file", FileID: file.FileID}, f.upload(t, f.web, 2), f.upload(t, f.web, 3)}
	prepared, err := a.Prepare(f.ctx, f.db, f.web, "", "", input)
	must(t, err)
	policy, err := filepolicy.System(f.db)
	must(t, err)
	policy.FileLimits.MaxFiles = 2
	policy, err = filepolicy.SaveSystem(f.db, policy)
	must(t, err)
	check := func(err error) {
		t.Helper()
		if a.Status(err) != 413 || !strings.Contains(err.Error(), "每条消息最多 2 个附件") {
			t.Fatal("expected configured attachment count", err)
		}
	}
	_, err = a.Prepare(f.ctx, f.db, f.web, "", "", input)
	check(err)
	run := f.agent(t, 836, "running")
	check(f.db.Transaction(func(tx *gorm.DB) error { return a.Bind(tx, run, prepared) }))
	must(t, f.db.Transaction(func(tx *gorm.DB) error { return a.Bind(tx, run, prepared[:2]) }))
}

func TestFileCapacity(t *testing.T) {
	f := setup(t)
	t.Setenv("APPENV_CHAT_IMAGES_WORKSPACES", "")
	policy, err := filepolicy.System(f.db)
	must(t, err)
	if policy.FileLimits.MaxBytes != 20<<20 || policy.FileLimits.MaxTotalBytes != 50<<20 {
		t.Fatal("unexpected defaults")
	}
	policy.FileLimits = &a.FileLimits{MaxFiles: 4, MaxBytes: 7 << 20, MaxTotalBytes: 12 << 20}
	policy, err = filepolicy.SaveSystem(f.db, policy)
	must(t, err)
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	t.Setenv("TMP", temp)
	body := bytes.Repeat([]byte("z"), 7<<20)
	if _, err := a.Stage(io.MultiReader(bytes.NewReader(body), strings.NewReader("x")), policy.FileLimits.MaxBytes); !errors.Is(err, a.ErrTooLarge) {
		t.Fatal("over-limit stage", err)
	}
	stage, err := a.Stage(bytes.NewReader(body), policy.FileLimits.MaxBytes)
	must(t, err)
	first, err := stage.Upload(f.ctx, f.db, f.web, "benchmark.log", "text/plain")
	stage.Close()
	must(t, err)
	if first.TextBytes != 0 || first.SizeBytes != int64(len(body)) {
		t.Fatal("incorrect original metadata")
	}
	second, err := a.UploadNamed(f.ctx, f.db, f.web, "copy.json", body, "application/json")
	must(t, err)
	if len(f.mem.data) != 1 || first.FileID == second.FileID {
		t.Fatal("expected reuse with a distinct authorization")
	}
	batch := a.Inputs{{Type: "file", FileID: first.FileID}, {Type: "file", FileID: second.FileID}}
	if _, err := a.Prepare(f.ctx, f.db, f.web, "", "", batch); !errors.Is(err, a.ErrTooLarge) {
		t.Fatal("batch limit", err)
	}
	policy.FileLimits.MaxBytes = 1 << 20
	_, err = filepolicy.SaveSystem(f.db, policy)
	must(t, err)
	if _, err := a.UploadNamed(f.ctx, f.db, f.web, "copy.json", body, "application/json"); !errors.Is(err, a.ErrTooLarge) {
		t.Fatal("lowered policy ignored at upload", err)
	}
	r := f.agent(t, 837, "running")
	if err := f.db.Transaction(func(tx *gorm.DB) error { return a.Bind(tx, r, batch[:1]) }); !errors.Is(err, a.ErrTooLarge) {
		t.Fatal("lowered policy ignored at bind", err)
	}
	if raw, _, err := a.Content(f.ctx, f.db, f.web, first.FileID); err != nil || !bytes.Equal(raw, body) {
		t.Fatal("policy change retroactively revoked download", err)
	}
	if entries, err := os.ReadDir(temp); err != nil || len(entries) != 0 {
		t.Fatal("temporary upload leaked")
	}

	t.Run("streaming text windows", func(t *testing.T) {
		const needle = "跨段搜索"
		const hit = 4*a.FileWindow - 2
		text := strings.Repeat("x", hit) + needle + strings.Repeat("中文", 25000)
		open := func(body string, id int) (a.FileAccess, string) {
			t.Helper()
			v, err := a.UploadNamed(f.ctx, f.db, f.web, "sample.log", []byte("\ufeff"+body), "text/plain")
			must(t, err)
			access := bindFile(t, f, v, id)
			list, err := access.List(f.ctx, "")
			must(t, err)
			return access, list[0].ID
		}
		access, id := open(text, 838)
		q := a.FileQuery{ID: id, Operation: "search", Query: needle, Offset: 7}
		found, err := access.Read(f.ctx, q)
		must(t, err)
		if found.Offset != hit-256 || !found.Truncated || found.Text != text[found.Offset:found.NextOffset] || !strings.Contains(found.Text, needle) {
			t.Fatal("lost a search result at a buffer boundary")
		}
		q.Offset = hit + len(needle)
		miss, err := access.Read(f.ctx, q)
		must(t, err)
		if miss.Status != "no_match" || miss.Offset != q.Offset || miss.NextOffset != len(text) || miss.Truncated {
			t.Fatal("invalid cursor after an unsuccessful search")
		}
		q = a.FileQuery{ID: id, Operation: "read", Offset: hit + 1}
		if _, err := access.Read(f.ctx, q); !errors.Is(err, a.ErrInvalid) {
			t.Fatal("accepted cursor inside a UTF-8 rune")
		}
		for q.Offset = 0; q.Offset < len(text); {
			page, err := access.Read(f.ctx, q)
			must(t, err)
			if page.Offset != q.Offset || page.NextOffset <= q.Offset || page.Text != text[q.Offset:page.NextOffset] || page.Truncated != (page.NextOffset < len(text)) {
				t.Fatal("broken text window")
			}
			q.Offset = page.NextOffset
		}
		binary, id := open(text+"\x00", 839)
		page, err := binary.Read(f.ctx, a.FileQuery{ID: id, Operation: "read"})
		must(t, err)
		if page.Status != "unsupported_format" || page.Text != "" {
			t.Fatal("returned a text prefix of binary data")
		}
	})
}
