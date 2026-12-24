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
	"strings"
	"testing"

	controller "github.com/allotroper/floqex/api/app/http/controllers/api/v1/attachments"
	model "github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/app/services/attach"
	a "github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/library/database"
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
	upload("debug", 422)
	w := upload("plaza", 200)
	var reply struct{ Data a.View }
	must(t, json.Unmarshal(w.Body.Bytes(), &reply))
	v := reply.Data
	if v.Name != name || v.Type != "document" || v.TextBytes != len(text) || v.SizeBytes != int64(len(original)) ||
		v.MimeType != "application/octet-stream" || v.FileID == "" || v.Expired || v.Width != 0 || v.Height != 0 {
		t.Fatal("invalid document metadata", v)
	}
	var row model.File
	must(t, f.db.Where("file_id=?", v.FileID).Take(&row).Error)
	fields, err := json.Marshal(row)
	must(t, err)
	if len(f.mem.data) != 1 || bytes.Contains(fields, []byte("secret")) || strings.Contains(w.Body.String(), "secret") ||
		strings.Contains(w.Body.String(), row.ObjectKey) || !bytes.Contains(f.mem.data[row.ObjectKey], original) {
		t.Fatal("expected a single private object and metadata-only response")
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
	doc := a.Input{Type: "document", FileID: v.FileID}
	items, err := a.Prepare(f.ctx, f.db, f.web, "", "", a.Inputs{image, doc})
	must(t, err)
	run := a.Run{Scope: f.web, ID: "1977a02a-ff48-4fc4-815a-c4bc5e42781d", Kind: "workflow", VersionID: "42", ConversationID: "100"}
	must(t, f.db.Transaction(func(tx *gorm.DB) error { return a.Bind(tx, run, items) }))
	images, err := a.Images(f.ctx, f.db, run, "", true)
	must(t, err)
	if len(images) != 1 || images[0].Ordinal != 1 || !bytes.Equal(images[0].Data, synthetic(3)) {
		t.Fatal("mixed attachments crossed the image channel")
	}
	content, err := a.Documents(f.ctx, f.db, run, "")
	must(t, err)
	prefix, data, ok := strings.Cut(content, "\n")
	var docs []struct {
		Name, Text string
		Ordinal    int
	}
	must(t, json.Unmarshal([]byte(data), &docs))
	if !ok || prefix == "" || len(docs) != 1 || docs[0].Name != name || docs[0].Ordinal != 2 || docs[0].Text != text || strings.Contains(content, v.FileID) {
		t.Fatal("expected the exact extracted text in user content")
	}
	views, err := a.ForRun(f.db, run)
	must(t, err)
	if len(views) != 2 || views[1].Name != name || views[1].TextBytes != len(text) || views[1].Expired {
		t.Fatal("document metadata missing from history")
	}
	// Corrupting even the parsed portion must invalidate the entire envelope.
	obj := f.mem.data[row.ObjectKey]
	obj[len(obj)-1] ^= 1
	download("20", 503)
	if _, err := a.Documents(f.ctx, f.db, run, ""); !errors.Is(err, a.ErrUnavailable) {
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
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	for _, tc := range []struct {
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
		v, err := a.UploadNamed(f.ctx, f.db, f.web, "private."+tc.ext, tc.body, tc.mime)
		if err != nil || v.TextBytes != len(parsed) || v.Type != "document" {
			t.Fatal("failed to parse", tc.ext, err)
		}
		raw, _, err := a.Preview(f.ctx, f.db, f.web, v.FileID)
		must(t, err)
		if !bytes.Equal(raw, tc.body) {
			t.Fatal("mismatched download", tc.ext)
		}
	}
	count := len(f.mem.data)
	for _, name := range []string{"partial", "empty", "errors", "redirect", "large", "unavailable", "timeout"} {
		want := 422
		if name == "large" {
			want = 413
		}
		if name == "timeout" || name == "unavailable" {
			want = 503
		}
		_, err := a.UploadNamed(f.ctx, f.db, f.web, "file.pdf", []byte("%PDF-"+name), "application/pdf")
		if a.Status(err) != want || strings.Contains(err.Error(), "untrusted-details") || len(f.mem.data) != count {
			t.Fatalf("unsafe conversion response %s: %v", name, err)
		}
	}
}

func TestDocumentValidation(t *testing.T) {
	f := setup(t)
	var items a.Inputs
	must(t, json.Unmarshal([]byte(`[{"type":"document","file_id":"doc"},{"type":"image","file_id":"picture"}]`), &items))
	if !items.HasImages() || !items.HasDocuments() || items[:1].HasImages() || items[1:].HasDocuments() {
		t.Fatal("input kinds not separated")
	}
	if err := json.Unmarshal([]byte(`[{"type":"document","url":"https://example.com/item.pdf"}]`), &items); !errors.Is(err, a.ErrInvalid) {
		t.Fatal("remote document import allowed")
	}
	t.Setenv("APPENV_DEEPCORE.DOCLING_URL", "")
	for _, tc := range []struct {
		name, typ string
		body      []byte
		want      int
	}{
		{"bad.doc", "", []byte("word"), 422},
		{"bad.xls", "", []byte("excel"), 422},
		{"bad.html", "", []byte("html"), 422},
		{"../bad.md", "", []byte("test"), 422},
		{"bad\r\n.txt", "", []byte("test"), 422},
		{"bad\u202e.txt", "", []byte("test"), 422},
		{"bad.txt", "image/png", []byte("test"), 422},
		{"bad.txt", "", synthetic(1), 422},
		{"bad.txt", "", []byte("a\x00b"), 422},
		{"bad.txt", "", []byte("a\xffb"), 422},
		{"blank.csv", "", []byte("\ufeff  \n"), 422},
		{"bad.pdf", "", []byte("test"), 422},
		{"bad.docx", "", office(t, "xlsx", "<workbook/>", nil), 422},
		{"bad.docx", "", office(t, "docx", "<doc>text</doc>", map[string]string{"../file": "x"}), 422},
		{"bomb.docx", "", office(t, "docx", "<doc>text</doc>", map[string]string{"data": strings.Repeat("a", 16<<20)}), 422},
		{"large.docx", "", office(t, "docx", "<doc>"+strings.Repeat("x", a.MaxDocumentText+1)+"</doc>", nil), 413},
		{"large.txt", "", bytes.Repeat([]byte{'a'}, a.MaxDocumentText+1), 413},
		{"large.txt", "", make([]byte, a.MaxBytes+1), 413},
	} {
		if _, err := a.UploadNamed(f.ctx, f.db, f.web, tc.name, tc.body, tc.typ); a.Status(err) != tc.want {
			t.Errorf("unexpected status for %q: %v", tc.name, err)
		}
	}
	if len(f.mem.data) != 0 {
		t.Fatal("stored rejected documents")
	}
	v, err := a.UploadNamed(f.ctx, f.db, f.web, "valid.txt", bytes.Repeat([]byte{'a'}, a.MaxDocumentText), "text/plain")
	must(t, err)
	doc := a.Input{Type: "document", FileID: v.FileID}
	debug := f.web
	debug.Origin = "debug"
	for _, s := range []a.Scope{debug, f.api} {
		if _, err := a.UploadNamed(f.ctx, f.db, s, "unsupported.txt", []byte("text"), "text/plain"); a.Status(err) != 422 {
			t.Fatal("document upload allowed outside Plaza")
		}
		if _, err := a.Prepare(f.ctx, f.db, s, "", "", a.Inputs{doc}); a.Status(err) != 422 {
			t.Fatal("document reference allowed outside Plaza")
		}
	}
	r := f.agent(t, 530, "running")
	small, err := a.UploadNamed(f.ctx, f.db, f.web, "other.md", []byte("test"), "")
	must(t, err)
	if err := f.db.Transaction(func(tx *gorm.DB) error {
		return a.Bind(tx, r, a.Inputs{doc, {Type: "document", FileID: small.FileID}})
	}); a.Status(err) != 413 {
		t.Fatal("combined text budget ignored", err)
	}
	if err := a.Bind(f.db, r, a.Inputs{{Type: "image", FileID: v.FileID}}); !errors.Is(err, a.ErrDenied) {
		t.Fatal("document masquerading as image")
	}
	input := a.Inputs{doc, f.upload(t, f.web, 1)}
	must(t, f.db.Transaction(func(tx *gorm.DB) error { return a.Bind(tx, r, input) }))
	must(t, a.Grant(f.db, r, "image-only"))
	if _, err := a.Documents(f.ctx, f.db, r, "image-only"); !errors.Is(err, a.ErrDenied) {
		t.Fatal("image access implied document access")
	}
	must(t, a.GrantDocuments(f.db, r, "document-only"))
	if _, err := a.Images(f.ctx, f.db, r, "document-only", true); !errors.Is(err, a.ErrDenied) {
		t.Fatal("document access implied image access")
	}
	if _, err := a.Documents(f.ctx, f.db, r, "document-only"); err != nil {
		t.Fatal(err)
	}
}
