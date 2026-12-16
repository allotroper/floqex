package storage_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	controller "github.com/allotroper/floqex/api/app/http/controllers/api/v1/storage"
	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/allotroper/floqex/api/app/models/upload_storage"
)

func TestUploadDeduplication(t *testing.T) {
	f := setupUpload(t)
	f.router.POST("/check/:workspace_id", new(controller.StorageController).CheckUpload)
	const split = 5 << 20
	data := append(bytes.Repeat([]byte("a"), split), []byte("结束")...)
	sum := fmt.Sprintf("%x", sha256.Sum256(data))
	wrong := strings.Repeat("0", 64)
	check := func(user, space, name, digest string, size, want int) result {
		t.Helper()
		body, err := json.Marshal(map[string]any{
			"name": name, "file_size": size, "sha256": digest,
			"user_id": "11", "workspace_id": "101", // 不可信的归属字段
		})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/check/"+space, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		return f.post(user, req, want)
	}
	miss := func(r result) {
		t.Helper()
		if r.Reused || r.Storage != nil {
			t.Fatal("unexpected match or disclosure")
		}
	}
	wantStored := func(n int) {
		t.Helper()
		var rows struct{ Total, Complete int }
		if err := f.db.Model(&upload_storage.UploadStorage{}).Select("COUNT(*) AS total, COUNT(hash) AS complete").Scan(&rows).Error; err != nil {
			t.Fatal(err)
		}
		if stored, _, _ := objectStats(); stored != n || rows.Total != n || rows.Complete != n {
			t.Fatalf("expected %d originals, got %d objects, %d completed and %d pending records", n, stored, rows.Complete, rows.Total-rows.Complete)
		}
	}

	// 两个客户端都已开始上传。后完成的旧客户端没有传 SHA-256。
	start := f.send("11", "101", "原件.md", 1, 2, data[:split], result{}, 200, sum)
	miss(check("11", "101", "原件.md", sum, len(data), 200))
	f.send("11", "101", "原件.md", 2, 2, data[split:], start, 422, wrong)
	f.send("11", "101", "原件.md", 2, 2, data[split:], start, 422)
	other := f.send("11", "101", "备份.md", 1, 2, data[:split], result{}, 200)
	f.send("11", "101", "备份.md", 2, 2, data[split:], other, 422, sum)
	first := f.send("11", "101", "原件.md", 2, 2, data[split:], start, 200, sum)
	if first.Reused || first.Storage == nil || first.Storage.ID == "" {
		t.Fatal("missing original upload")
	}
	id := first.Storage.ID
	wantReused := func(r result) {
		t.Helper()
		if !r.Reused || r.Storage == nil || r.Storage.ID != id || r.Storage.Name != "原件.md" || r.Storage.FileSize != int64(len(data)) {
			t.Fatal("expected original ID, name and size on reuse")
		}
	}
	wantReused(f.send("11", "101", "备份.md", 2, 2, data[split:], other, 200))
	wantStored(1)
	// 即使所有分片声明了相同摘要，服务端仍需验证合并后的字节并清理错误原件。
	bad := f.send("11", "101", "不匹配.md", 1, 2, data[:split], result{}, 200, sum)
	f.send("11", "101", "不匹配.md", 2, 2, []byte("改动"), bad, 422, sum)
	wantStored(1)

	policy := file_policy.Default()
	if err := f.db.Model(&policy).Update("chunk_size_mb", 6).Error; err != nil {
		t.Fatal(err)
	}
	_, writes, reads := objectStats()
	wantReused(check("11", "101", "改名.MARKDOWN", sum, len(data), 200))
	check("", "101", "原件.md", sum, len(data), 403)
	miss(check("12", "101", "原件.md", sum, len(data), 200))
	miss(check("11", "102", "原件.md", sum, len(data), 200))
	miss(check("11", "101", "原件.pdf", sum, len(data), 200))
	miss(check("11", "101", "原件.md", wrong, len(data), 200))
	miss(check("11", "101", "原件.md", sum, len(data)-1, 200))
	check("11", "101", "原件.md", "abc", len(data), 422)
	check("11", "101", "原件.md", sum, 21<<20, 422)
	wantReused(f.send("11", "101", "改名.markdown", 1, 1, data, result{}, 200))
	if _, written, read := objectStats(); written != writes || read != reads {
		t.Fatal("verified duplicate should require metadata only")
	}

	// 客户端声明已存在的摘要，实际发送了不同内容。
	data[0] = 'b'
	f.send("11", "101", "原件.md", 1, 1, data, result{}, 422, sum)
	wantStored(1)
	data[0] = 'a'

	row := upload_storage.Get(id)
	update := func(field string, value any) {
		t.Helper()
		if err := f.db.Model(&row).UpdateColumn(field, value).Error; err != nil {
			t.Fatal(err)
		}
	}
	update("content_sha256", nil)
	miss(check("11", "101", "原件.md", wrong, len(data), 200))
	wantReused(check("11", "101", "原件.md", sum, len(data), 200))
	if digest := upload_storage.Get(id).ContentSHA256; digest == nil || *digest != sum {
		t.Fatal("legacy upload did not receive server-computed digest")
	}
	if _, _, read := objectStats(); read != reads+1 {
		t.Fatal("expected just one read to fingerprint a legacy file")
	}

	update("archived_at", time.Now())
	check("11", "101", "原件.md", sum, len(data), 409)
	f.send("11", "101", "原件.md", 1, 1, data, result{}, 409)
	if upload_storage.Get(id).ArchivedAt == nil {
		t.Fatal("duplicate check must not restore an archived file")
	}
	// 历史重复记录可能共享原件。一条已归档的命中不应遮挡尚未回填的可用记录。
	legacy := upload_storage.Get(id)
	legacy.ID, legacy.ContentSHA256, legacy.ArchivedAt = "", nil, nil
	if err := f.db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	if got := check("11", "101", "原件.md", sum, len(data), 200); !got.Reused || got.Storage == nil || got.Storage.ID != legacy.ID {
		t.Fatal("expected the active legacy upload")
	}
	if err := f.db.Delete(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	update("archived_at", nil)
	wantReused(check("11", "101", "原件.md", sum, len(data), 200))

	data[0] = 'b'
	changed := f.send("11", "101", "原件.md", 1, 1, data, result{}, 200)
	if changed.Reused || changed.Storage == nil || changed.Storage.ID == id {
		t.Fatal("same name and size with different bytes must produce a new original")
	}
	tag := *row.Hash
	update("hash", "stale")
	miss(check("11", "101", "原件.md", sum, len(data), 200))
	update("hash", tag)
	update("path", "missing.md")
	miss(check("11", "101", "原件.md", sum, len(data), 200))
	wantStored(2)
}

// The matching legacy file is beyond both the SQL page and per-request
// hashing limits. An incomplete search must not authorize another upload.
func TestLegacyUploadCheckBatches(t *testing.T) {
	f := setupUpload(t)
	f.router.POST("/check/:workspace_id", new(controller.StorageController).CheckUpload)
	var original result
	var data []byte
	for i := 0; i < 129; i++ {
		data = []byte(fmt.Sprintf("row,%03d", i))
		original = f.send("11", "101", "old.csv", 1, 1, data, result{}, 200)
	}
	if err := f.db.Model(&upload_storage.UploadStorage{}).Where("workspace_id = ?", "101").
		UpdateColumn("content_sha256", nil).Error; err != nil {
		t.Fatal(err)
	}
	_, writes, reads := objectStats()
	body := fmt.Sprintf(`{"name":"copy.csv","file_size":%d,"sha256":"%x"}`, len(data), sha256.Sum256(data))
	request := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/check/101", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-User", "11")
		rec := httptest.NewRecorder()
		f.router.ServeHTTP(rec, req)
		return rec
	}
	first := request()
	if first.Code != 409 || !strings.Contains(first.Body.String(), `"code":"UPLOAD_CHECK_PENDING"`) {
		t.Fatal("expected pending legacy verification")
	}
	next := request()
	var response struct{ Data result }
	if next.Code != 200 || json.Unmarshal(next.Body.Bytes(), &response) != nil || !response.Data.Reused ||
		response.Data.Storage == nil || original.Storage == nil || response.Data.Storage.ID != original.Storage.ID {
		t.Fatal("did not resume the legacy check at the matching file")
	}
	if _, written, read := objectStats(); written != writes || read != reads+129 {
		t.Fatal("should read each old object once without writing a duplicate")
	}
}
