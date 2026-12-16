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

// 使用真正的 MinIO 客户端，替身只实现本用例涉及的 S3 操作。
func TestMain(m *testing.M) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		key, q := r.URL.Path, r.URL.Query()
		switch {
		case q.Has("location"):
			fmt.Fprint(w, "<LocationConstraint>us-east-1</LocationConstraint>")
		case r.Method == "HEAD":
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
			objects[key] = append(objects[key], data...)
			w.Header().Set("ETag", "part")
		case r.Method == "GET" && q.Has("uploadId"):
			fmt.Fprintf(w, "<ListPartsResult><Part><PartNumber>1</PartNumber><ETag>part</ETag><Size>%d</Size></Part></ListPartsResult>", len(objects[key]))
		case r.Method == "POST" && q.Has("uploadId"):
			fmt.Fprintf(w, "<CompleteMultipartUploadResult><Bucket>test</Bucket><ETag>%s</ETag></CompleteMultipartUploadResult>", rand.Text())
		case r.Method == "GET":
			w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
			w.Header().Set("Content-Length", strconv.Itoa(len(objects[key])))
			w.Write(objects[key])
		case r.Method == "DELETE":
			delete(objects, key)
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
}

func TestDatasetUpload(t *testing.T) {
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
	if err = db.AutoMigrate(&upload_storage.UploadStorage{}); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/upload/:workspace_id", func(c *gin.Context) {
		c.Set("current_user_id", c.GetHeader("X-Test-User"))
		new(controller.StorageController).UploadChunk(c)
	})
	send := func(user, space, name string, index, total int, data []byte, prior result, want int) result {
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
		req.Header.Set("X-Test-User", user)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("part %d/%d: HTTP %d, expected %d", index, total, rec.Code, want)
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
		return response.Data
	}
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
}
