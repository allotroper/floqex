package dataset_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/upload_storage"
	"github.com/allotroper/floqex/api/app/services/dataset"
	"github.com/allotroper/floqex/api/library/cache"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/extractor"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/storage/minio"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type previewCache struct {
	cache.Store
	t      *testing.T
	values sync.Map
}

func (c *previewCache) Get(key string) string {
	value, _ := c.values.Load(key)
	text, _ := value.(string)
	return text
}

func (c *previewCache) Set(key, value string, ttl time.Duration) {
	if ttl <= 0 || ttl > 10*time.Minute || strings.Contains(key, "sample") {
		c.t.Error("expected expiring preview with opaque key")
	}
	c.values.Store(key, value)
}

func previewFixture(t *testing.T, path, ext string, size int64) (*gorm.DB, knowledge.ProcessRule) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	oldDB, oldCache := database.DB, cache.Cache
	database.DB, cache.Cache = db, &cache.Service{Store: &previewCache{t: t}}
	t.Cleanup(func() { database.DB, cache.Cache = oldDB, oldCache; conn.Close() })
	if err := db.AutoMigrate(&upload_storage.UploadStorage{}); err != nil {
		t.Fatal(err)
	}
	user, hash := "11", "original"
	file := upload_storage.UploadStorage{BaseModel: models.BaseModel{ID: "1"}, WorkspaceId: "10", UserId: &user, Type: "datasets",
		UploadFile: extractor.UploadFile{Path: path, Extension: ext, Hash: &hash, FileSize: size}}
	if err := db.Create(&file).Error; err != nil {
		t.Fatal(err)
	}
	return db, knowledge.ProcessRule{Mode: knowledge.ModeManual, Rules: knowledge.Rules{
		Segmentation: knowledge.Segmentation{Separator: "\n", MaxTokens: 100},
	}}
}

// MinIO initializes its client once per process. Keep its loopback endpoint
// alive across -count runs, but install fresh fixtures for each test.
var (
	rangeServer  *httptest.Server
	rangeHandler atomic.Value
)

func TestMain(m *testing.M) {
	rangeServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rangeHandler.Load().(http.HandlerFunc)(w, r)
	}))
	defer rangeServer.Close()
	m.Run()
}

func TestPreviewRangesAndCache(t *testing.T) {
	const firstBlock = 16 << 10
	const fileSize = 20 << 20
	content := "\ufeff" + strings.Repeat("订单编号 KT771\n", 1200)
	content += strings.Repeat("X", fileSize-len(content))
	// The second sample crosses the first Range boundary inside a Chinese rune.
	boundary := strings.Repeat("\n", firstBlock-1) + strings.Repeat("样本\n", 5000)
	empty := strings.Repeat(" ", 300<<10) + "tail"
	var fetched, reads atomic.Int64
	rangeHandler.Store(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Query().Has("location"):
			io.WriteString(w, "<LocationConstraint>us-east-1</LocationConstraint>")
		case r.Method == http.MethodHead:
			w.WriteHeader(200)
		case r.Method == http.MethodGet:
			data := content
			if strings.HasSuffix(r.URL.Path, "/boundary.md") {
				data = boundary
			} else if strings.HasSuffix(r.URL.Path, "/empty.md") {
				data = empty
			}
			var start, end int
			if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil || start < 0 || end >= len(data) || end < start {
				t.Errorf("unexpected request: %q", r.Header.Get("Range"))
				w.WriteHeader(400)
				return
			}
			reads.Add(1)
			fetched.Add(int64(end - start + 1))
			w.Header().Set("ETag", `"test"`)
			http.ServeContent(w, r, "sample.md", time.Unix(1000, 0), strings.NewReader(data))
		default:
			w.WriteHeader(400)
		}
	}))
	t.Setenv("APPENV_DEEPCORE.DISK_DRIVER", "minio")
	t.Setenv("APPENV_MINIO.ENDPOINT", strings.TrimPrefix(rangeServer.URL, "http://"))
	t.Setenv("APPENV_MINIO.BUCKET", "test")
	t.Setenv("APPENV_MINIO.ACCESS_KEY", rand.Text())
	t.Setenv("APPENV_MINIO.SECRET_KEY", rand.Text())
	minio.InitMinio()
	db, rule := previewFixture(t, "sample.md", "md", fileSize)
	request := func(rule knowledge.ProcessRule) dataset.PreviewResult {
		t.Helper()
		result, err := dataset.IndexingPreview(t.Context(), "10", "11", extractor.StorageUploadStorage, "1", rule, store.IndexingMethodExpensive)
		if err != nil || !result.Truncated || len(result.Preview) != 10 || result.Total != 10 {
			t.Fatalf("invalid preview: %d/%d %v", len(result.Preview), result.Total, err)
		}
		return result
	}
	first := request(rule)
	if fetched.Load() != firstBlock || reads.Load() != 1 || first.Preview[0].PageContent != "订单编号 KT771" {
		t.Fatalf("expected just one prefix range, got %d bytes in %d requests", fetched.Load(), reads.Load())
	}
	again := request(rule)
	if reads.Load() != 1 || first.Preview[0].MetaData.DocumentId != again.Preview[0].MetaData.DocumentId {
		t.Fatal("a cache hit repeated the read or split")
	}
	t.Logf("%d-byte object: %d bytes fetched on first preview, no additional request on second", fileSize, fetched.Load())
	for _, scope := range [][2]string{{"10", "12"}, {"20", "11"}} {
		if got, err := dataset.IndexingPreview(t.Context(), scope[0], scope[1], extractor.StorageUploadStorage, "1", rule, store.IndexingMethodExpensive); !errors.Is(err, exceptions.ErrCoreUploadStorageNotReady) || len(got.Preview) > 0 {
			t.Fatal("cached content accessible outside the authorized scope")
		}
	}
	if err := db.Model(&upload_storage.UploadStorage{}).Where("id = ?", "1").UpdateColumn("archived_at", time.Now()).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := dataset.IndexingPreview(t.Context(), "10", "11", extractor.StorageUploadStorage, "1", rule, store.IndexingMethodExpensive); !errors.Is(err, exceptions.ErrCoreUploadStorageNotReady) {
		t.Fatal("archived file served from preview cache")
	}
	if _, err := dataset.PrepareUpload(t.Context(), "10", "11", extractor.StorageUploadStorage, "1"); !errors.Is(err, exceptions.ErrCoreUploadStorageNotReady) {
		t.Fatal("archived file can be imported")
	}
	if err := db.Model(&upload_storage.UploadStorage{}).Where("id = ?", "1").UpdateColumn("archived_at", nil).Error; err != nil {
		t.Fatal(err)
	}
	changed := rule
	changed.Rules.Segmentation.ChunkOverlap = 1
	request(changed)
	if reads.Load() != 2 {
		t.Fatal("rule change reused stale segments")
	}
	update := func(fields map[string]any) {
		t.Helper()
		if err := db.Model(&upload_storage.UploadStorage{}).Where("id = ?", "1").UpdateColumns(fields).Error; err != nil {
			t.Fatal(err)
		}
	}
	update(map[string]any{"hash": "new"})
	request(rule)
	if reads.Load() != 3 {
		t.Fatal("file version change reused stale segments")
	}
	update(map[string]any{"path": "boundary.md", "file_size": len(boundary)})
	if got := request(rule); got.Preview[0].PageContent != "样本" || reads.Load() != 5 || fetched.Load() != 5*firstBlock {
		t.Fatal("ranges overlap, skip bytes, or split UTF-8")
	}
	before := fetched.Load()
	update(map[string]any{"path": "empty.md", "file_size": len(empty)})
	if _, err := dataset.IndexingPreview(t.Context(), "10", "11", extractor.StorageUploadStorage, "1", rule, store.IndexingMethodExpensive); err == nil ||
		!strings.Contains(err.Error(), "文档开头") || fetched.Load()-before != 256<<10 {
		t.Fatal("expected bounded reads and a preview-specific error for a long blank prefix")
	}
	update(map[string]any{"hash": nil})
	if _, err := dataset.IndexingPreview(t.Context(), "10", "11", extractor.StorageUploadStorage, "1", rule, store.IndexingMethodExpensive); !errors.Is(err, exceptions.ErrCoreUploadStorageNotReady) {
		t.Fatal("incomplete upload served from cache")
	}
}

func TestPreviewPageIsolation(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("APPENV_DEEPCORE.DISK_DRIVER", "local")
	const pdf = "%PDF-1.7\n%%EOF"
	if err := os.WriteFile("sample.pdf", []byte(pdf), 0600); err != nil {
		t.Fatal(err)
	}
	_, rule := previewFixture(t, "sample.pdf", "pdf", int64(len(pdf)))
	var ranged, full atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, _, err := r.FormFile("files")
		if err != nil {
			t.Error(err)
			return
		}
		defer f.Close()
		data, err := io.ReadAll(f)
		if err != nil || string(data) != pdf {
			t.Error("incomplete source")
		}
		pages := r.MultipartForm.Value["page_range"]
		switch strings.Join(pages, ",") {
		case "1,5":
			if ranged.Add(1) == 1 {
				io.WriteString(w, `{"status":"partial_success","document":{"md_content":"not usable"}}`)
				return
			}
			io.WriteString(w, `{"status":"success","document":{"md_content":"page 1\npage 5"}}`)
		case "":
			full.Add(1)
			io.WriteString(w, `{"status":"success","document":{"md_content":"page 1\npage 5\npage 6"}}`)
		default:
			t.Error("wrong page range")
		}
	}))
	defer server.Close()
	t.Setenv("APPENV_DEEPCORE.DOCLING_URL", server.URL)
	preview := func(rule knowledge.ProcessRule) (dataset.PreviewResult, error) {
		return dataset.IndexingPreview(t.Context(), "10", "11", extractor.StorageUploadStorage, "1", rule, store.IndexingMethodExpensive)
	}
	bad := rule
	bad.Rules.Segmentation.ChunkOverlap = 100
	if _, err := preview(bad); err == nil || ranged.Load() != 0 {
		t.Fatal("invalid rule triggered conversion")
	}
	if _, err := preview(rule); err == nil {
		t.Fatal("partial conversion accepted")
	}
	result, err := preview(rule)
	if err != nil || !result.Truncated || result.Total != 2 || result.Preview[1].PageContent != "page 5" {
		t.Fatalf("invalid partial preview: %v", err)
	}
	updated := rule
	updated.Rules.Segmentation.Separator = "\n\n"
	if got, err := preview(updated); err != nil || got.Total != 1 || ranged.Load() != 2 || full.Load() != 0 {
		t.Fatal("changing the rule did not reuse extracted text")
	}
	file, err := dataset.PrepareUpload(t.Context(), "10", "11", extractor.StorageUploadStorage, "1")
	if err != nil || full.Load() != 1 {
		t.Fatalf("indexing reused a partial artifact: %v", err)
	}
	data, err := os.ReadFile(file.Path)
	if err != nil || !strings.Contains(string(data), "page 6") {
		t.Fatal("later page omitted from full index source")
	}
}

func TestPreviewCancellation(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("APPENV_DEEPCORE.DISK_DRIVER", "local")
	const pdf = "%PDF-1.7\n%%EOF"
	if err := os.WriteFile("sample.pdf", []byte(pdf), 0600); err != nil {
		t.Fatal(err)
	}
	_, rule := previewFixture(t, "sample.pdf", "pdf", int64(len(pdf)))
	var calls atomic.Int32
	started := make(chan struct{})
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if calls.Add(1) == 1 {
			close(started)
			select {
			case <-r.Context().Done():
			case <-ctx.Done():
			}
			return
		}
		io.WriteString(w, `{"status":"success","document":{"md_content":"new text"}}`)
	}))
	defer server.Close()
	defer stop()
	t.Setenv("APPENV_DEEPCORE.DOCLING_URL", server.URL)
	type outcome struct {
		result dataset.PreviewResult
		err    error
	}
	preview := func(ctx context.Context, rule knowledge.ProcessRule, ch chan<- outcome) {
		result, err := dataset.IndexingPreview(ctx, "10", "11", extractor.StorageUploadStorage, "1", rule, store.IndexingMethodExpensive)
		ch <- outcome{result, err}
	}
	initial, cancel := context.WithCancel(ctx)
	defer cancel()
	first := make(chan outcome, 1)
	go preview(initial, rule, first)
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("parser did not start")
	}
	// Changing settings can cancel a slow parse while other callers are
	// waiting on the same source. Each rule still needs its own segments.
	const n = 8
	next := make(chan outcome, n)
	for i := range n {
		updated := rule
		updated.Rules.Segmentation.ChunkOverlap = i % 2
		go preview(ctx, updated, next)
	}
	cancel()
	if got := <-first; !errors.Is(got.err, context.Canceled) {
		t.Errorf("expected cancellation, got %v", got.err)
	}
	for range n {
		got := <-next
		if got.err != nil || got.result.Total != 1 || got.result.Preview[0].PageContent != "new text" {
			t.Errorf("live request lost after cancellation: %v", got.err)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("expected exactly one successful retry, got %d calls", calls.Load())
	}
}
