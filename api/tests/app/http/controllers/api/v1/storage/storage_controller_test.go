package storage_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	controller "github.com/allotroper/floqex/api/app/http/controllers/api/v1/storage"
	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/allotroper/floqex/api/app/models/upload_storage"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/allotroper/floqex/api/library/storage/minio"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var endpoint string
var objectStats func() (stored, writes, reads int)
var clearObjects func()

// 使用真正的 MinIO 客户端，替身只实现本用例涉及的 S3 操作。
func TestMain(m *testing.M) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	tags := map[string]string{}
	var writes, reads int
	objectStats = func() (int, int, int) {
		mu.Lock()
		defer mu.Unlock()
		return len(tags), writes, reads
	}
	clearObjects = func() {
		mu.Lock()
		defer mu.Unlock()
		clear(objects)
		clear(tags)
		writes, reads = 0, 0
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		key, q := r.URL.Path, r.URL.Query()
		switch {
		case q.Has("location"):
			fmt.Fprint(w, "<LocationConstraint>us-east-1</LocationConstraint>")
		case r.Method == "HEAD" && strings.Trim(key, "/") == "test":
			w.WriteHeader(200)
		case r.Method == "POST" && q.Has("uploads"):
			fmt.Fprintf(w, "<InitiateMultipartUploadResult><UploadId>%s</UploadId></InitiateMultipartUploadResult>", rand.Text())
		case r.Method == "PUT":
			var reader io.Reader = r.Body
			if r.Header.Get("X-Amz-Decoded-Content-Length") != "" {
				reader = httputil.NewChunkedReader(reader)
			}
			data, err := io.ReadAll(reader)
			if err != nil {
				http.Error(w, "invalid part", http.StatusBadRequest)
				return
			}
			writes++
			objects[key] = append(objects[key], data...)
			w.Header().Set("ETag", "part")
		case r.Method == "GET" && q.Has("uploadId"):
			fmt.Fprintf(w, "<ListPartsResult><Part><PartNumber>1</PartNumber><ETag>part</ETag><Size>%d</Size></Part></ListPartsResult>", len(objects[key]))
		case r.Method == "POST" && q.Has("uploadId"):
			// 每次组装使用独立 ETag，保证用例能区分对象版本与内容摘要。
			tags[key] = rand.Text()
			fmt.Fprintf(w, "<CompleteMultipartUploadResult><Bucket>test</Bucket><ETag>%s</ETag></CompleteMultipartUploadResult>", tags[key])
		case r.Method == "GET" || r.Method == "HEAD":
			if tags[key] == "" {
				w.Header().Set("X-Minio-Error-Code", "NoSuchKey")
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if r.Method == "GET" {
				reads++
			}
			w.Header().Set("ETag", strconv.Quote(tags[key]))
			http.ServeContent(w, r, key, time.Now(), bytes.NewReader(objects[key]))
		case r.Method == "DELETE":
			delete(objects, key)
			delete(tags, key)
			w.WriteHeader(204)
		default:
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	endpoint = strings.TrimPrefix(server.URL, "http://")
	m.Run()
}

func startObjectStore(t *testing.T) {
	t.Helper()
	t.Cleanup(clearObjects)
	t.Setenv("APPENV_MINIO.ENDPOINT", endpoint)
	t.Setenv("APPENV_MINIO.BUCKET", "test")
	t.Setenv("APPENV_MINIO.ACCESS_KEY", rand.Text())
	t.Setenv("APPENV_MINIO.SECRET_KEY", rand.Text())
	minio.InitMinio()
}

type result struct {
	Key      string                        `json:"key"`
	UploadID string                        `json:"upload_id"`
	Storage  *upload_storage.UploadStorage `json:"storage"`
	Reused   bool                          `json:"reused"`
}

type fixture struct {
	t      *testing.T
	db     *gorm.DB
	router *gin.Engine
}

func setupUpload(t *testing.T) *fixture {
	t.Helper()
	startObjectStore(t)
	snowflake.InitSnowflakeNode()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	old := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = old; conn.Close() })
	if err = db.AutoMigrate(&upload_storage.UploadStorage{}, &file_policy.Policy{}); err != nil {
		t.Fatal(err)
	}
	policy := file_policy.Default()
	if err := db.Create(&policy).Error; err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("current_user_id", c.GetHeader("X-Test-User")) })
	router.POST("/upload/:workspace_id", new(controller.StorageController).UploadChunk)
	return &fixture{t: t, db: db, router: router}
}

func (f *fixture) send(user, space, name string, index, total int, data []byte, prior result, want int, digest ...string) result {
	t := f.t
	t.Helper()
	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	part, err := writer.CreateFormFile("chunk", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write(data); err != nil {
		t.Fatal(err)
	}
	fields := map[string]string{"index": strconv.Itoa(index), "total": strconv.Itoa(total), "type": "datasets", "name": name, "WorkspaceId": "other"}
	if len(digest) > 0 {
		fields["sha256"] = digest[0]
	}
	if prior.Key != "" {
		fields["key"] = prior.Key
		fields["upload_id"] = prior.UploadID
	}
	for k, v := range fields {
		if err = writer.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/upload/"+space, &form)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return f.post(user, req, want)
}

func (f *fixture) post(user string, req *http.Request, want int) result {
	t := f.t
	t.Helper()
	req.Header.Set("X-Test-User", user)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("%s: HTTP %d, expected %d", req.URL.Path, rec.Code, want)
	}
	if want == 409 && !strings.Contains(rec.Body.String(), `"code":"UPLOAD_ARCHIVED"`) {
		t.Fatal("missing archive conflict code")
	}
	if want != 200 {
		return result{}
	}
	var response struct {
		Status int
		Data   result
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || response.Status != 0 {
		t.Fatalf("upload response: %v", err)
	}
	if strings.HasPrefix(req.URL.Path, "/check/") || response.Data.Reused {
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("duplicate response should not be cached")
		}
		if !strings.Contains(rec.Body.String(), `"reused":`) {
			t.Fatal("missing duplicate decision")
		}
		for _, field := range []string{"path", "hash", "sha256", "content_sha256", "key", "upload_id"} {
			if strings.Contains(rec.Body.String(), `"`+field+`":`) {
				t.Fatalf("duplicate check returned private %s", field)
			}
		}
	}
	return response.Data
}

func TestDatasetUpload(t *testing.T) {
	f := setupUpload(t)
	db, send := f.db, f.send
	policy := file_policy.Default()
	check := func(r result, ext string, want []byte) {
		t.Helper()
		if r.Storage == nil || r.Storage.ID == "" {
			t.Fatal("missing storage ID")
		}
		file := upload_storage.Get(r.Storage.ID)
		if file.WorkspaceId != "101" || file.UserId == nil || *file.UserId != "11" || file.Hash == nil || *file.Hash == "" || file.Extension != ext || file.FileSize != int64(len(want)) {
			t.Fatalf("incorrect metadata for %s", ext)
		}
		got, err := (minio.Disk{}).Get(file.Path)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s bytes differ: %v", ext, err)
		}
	}
	pdf := []byte("%PDF-1.7\n%%EOF")
	send("11", "101", "file.pdf", 1, 1, []byte("not pdf"), result{}, 422)
	send("11", "101", "file.txt", 1, 1, pdf, result{}, 422)
	send("11", "101", "file.pdf", 1, 5, pdf, result{}, 422)
	send("11", "101", "file.pdf", 1, 1, nil, result{}, 422)
	check(send("11", "101", "资料.PDF", 1, 1, pdf, result{}, 200), "pdf", pdf)

	first := bytes.Repeat([]byte("a"), 5<<20)
	last := []byte("末尾")
	pending := send("11", "101", "doc.Md", 1, 2, first, result{}, 200)
	if pending.Key == "" || pending.UploadID == "" || pending.Storage != nil {
		t.Fatal("incorrect pending state")
	}
	send("12", "101", "doc.Md", 2, 2, last, pending, 422)
	send("11", "102", "doc.Md", 2, 2, last, pending, 422)
	send("11", "101", "doc.pdf", 2, 2, last, pending, 422)
	send("11", "101", "doc.Md", 2, 3, last, pending, 422)
	check(send("11", "101", "doc.Md", 2, 2, last, pending, 200), "md", append(first, last...))
	send("11", "101", "doc.Md", 2, 2, last, pending, 422)

	oversized := send("11", "101", "large.txt", 1, 2, first, result{}, 200)
	send("11", "101", "large.txt", 2, 2, make([]byte, (15<<20)+1), oversized, 422)

	malformed := send("11", "101", "bad.csv", 1, 2, first, result{}, 200)
	send("11", "101", "bad.csv", 2, 2, []byte{0}, malformed, 422)
	var count int64
	if err := db.Model(&upload_storage.UploadStorage{}).Where("hash IS NOT NULL").Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("unexpected completed rows %d: %v", count, err)
	}

	t.Run("limits", func(t *testing.T) {
		// A smaller workspace override must hold even if a client forges the
		// workspace form field, understates total, or pads the last part.
		custom := file_policy.Policy{Scope: "workspace:101", Revision: 1, Limits: file_policy.Limits{MaxFileSizeMB: 7, ChunkSizeMB: 6}}
		if err := db.Create(&custom).Error; err != nil {
			t.Fatal(err)
		}
		six := bytes.Repeat([]byte("B"), 6<<20)
		send("11", "101", "new.txt", 1, 2, first, result{}, 422)
		send("11", "101", "new.txt", 1, 3, six, result{}, 422)
		send("11", "101", "new.txt", 1, 1, append(six, 'X'), result{}, 422)
		send("11", "102", "other.txt", 1, 2, six, result{}, 422)
		bad := send("11", "101", "new.txt", 1, 2, six, result{}, 200)
		send("11", "101", "new.txt", 2, 2, bytes.Repeat([]byte("x"), (1<<20)+1), bad, 422)
		good := send("11", "101", "new.txt", 1, 2, six, result{}, 200)
		final := bytes.Repeat([]byte("c"), 1<<20)
		check(send("11", "101", "new.txt", 2, 2, final, good, 200), "txt", append(six, final...))
		stale := send("11", "101", "old.txt", 1, 2, six, result{}, 200)
		if err := db.Model(&custom).Update("chunk_size_mb", 5).Error; err != nil {
			t.Fatal(err)
		}
		send("11", "101", "old.txt", 2, 2, last, stale, 422)
		if err := db.Model(&policy).Update("max_file_size_mb", 1).Error; err != nil {
			t.Fatal(err)
		}
		send("11", "101", "small.txt", 1, 1, append(final, 'x'), result{}, 422)
		check(send("11", "101", "small.txt", 1, 1, final, result{}, 200), "txt", final)
		if err := db.Delete(&policy).Error; err != nil {
			t.Fatal(err)
		}
		send("11", "101", "unavailable.txt", 1, 1, final, result{}, 500)
	})
}
