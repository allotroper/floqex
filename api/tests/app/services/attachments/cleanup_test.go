package attachments_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	key "github.com/allotroper/floqex/api/app/models/apikey"
	model "github.com/allotroper/floqex/api/app/models/attachment"
	a "github.com/allotroper/floqex/api/app/services/attachments"
	storage "github.com/allotroper/floqex/api/library/storage/minio"
	"github.com/minio/minio-go/v7"
	"gorm.io/gorm"
)

func TestCleanupAndLeases(t *testing.T) {
	f := setup(t)
	pending := f.upload(t, f.web, 1)
	r := f.agent(t, 110, "waiting_approval")
	active := f.upload(t, f.web, 2)
	denied := a.Input{Type: "image", FileID: "unknown"}
	err := f.db.Transaction(func(tx *gorm.DB) error { return a.Bind(tx, r, a.Inputs{active, denied}) })
	if !errors.Is(err, a.ErrDenied) {
		t.Fatal("partial bind", err)
	}
	var file model.File
	must(t, f.db.Where("file_id=?", active.FileID).Take(&file).Error)
	if file.Status != model.Pending {
		t.Fatal("partial acceptance")
	}
	must(t, a.Bind(f.db, r, a.Inputs{active}))
	async := a.Run{Scope: f.api, ID: "111", Kind: "async", ConversationID: "115", VersionID: "42"}
	must(t, f.db.Create(&key.WorkflowRun{ID: async.ID, WorkspaceID: async.WorkspaceID, AppID: async.AppID, KeyID: async.ActorID, VersionID: "42", ConversationID: "115", Status: "queued"}).Error)
	must(t, a.Bind(f.db, async, a.Inputs{f.upload(t, f.api, 3)}))
	syncScope := f.web
	syncScope.Origin = "debug"
	syncScope.AppID = "31"
	syncRun := a.Run{Scope: syncScope, ID: "4fdcaf7e-862a-4e1b-85f4-5a8c0448cdcd", Kind: "workflow"}
	syncFile := f.upload(t, syncScope, 4)
	must(t, a.Bind(f.db, syncRun, a.Inputs{syncFile}))
	other := syncRun
	other.ID = "another"
	if err := a.Bind(f.db, other, a.Inputs{syncFile}); !errors.Is(err, a.ErrDenied) {
		t.Fatal("unscoped debug file reused")
	}
	f.now = f.now.AddDate(0, 0, 30)
	if _, _, err := a.Preview(f.ctx, f.db, f.web, active.FileID); !errors.Is(err, a.ErrExpired) {
		t.Fatal("expired preview", err)
	}
	if _, err := a.Prepare(f.ctx, f.db, f.web, "", "", a.Inputs{active}); !errors.Is(err, a.ErrExpired) {
		t.Fatal("expired reuse", err)
	}
	if _, err := a.Prepare(f.ctx, f.db, f.web, "", "", a.Inputs{pending}); !errors.Is(err, a.ErrExpired) {
		t.Fatal("expired pending", err)
	}
	stopA := a.KeepAlive(f.ctx, f.db, syncRun)
	f.now = f.now.Add(3 * time.Minute)
	stopB := a.KeepAlive(f.ctx, f.db, syncRun)
	stopA()
	f.mem.failDelete = true
	if err := a.Cleanup(f.ctx, f.db, 10); !errors.Is(err, a.ErrUnavailable) {
		t.Fatal("delete failure hidden", err)
	}
	if len(f.mem.data) != 4 {
		t.Fatal("unexpected deletion")
	}
	var retired model.File
	must(t, f.db.Where("file_id=?", pending.FileID).Take(&retired).Error)
	if retired.Status != model.Deleting || retired.DeleteAttempts != 1 || retired.RetryAt == nil {
		t.Fatal("missing durable retry")
	}
	f.mem.failDelete = false
	must(t, a.Cleanup(f.ctx, f.db, 10))
	if len(f.mem.data) != 4 {
		t.Fatal("ignored backoff")
	}
	f.now = f.now.Add(70 * time.Second)
	must(t, a.Cleanup(f.ctx, f.db, 10))
	if len(f.mem.data) != 3 {
		t.Fatal("wrong occupancy", len(f.mem.data))
	}
	if _, err := a.Images(f.ctx, f.db, syncRun, "", true); err != nil {
		t.Fatal("stale owner released successor", err)
	}
	stopB()
	must(t, a.Grant(f.db, r, "after-approval"))
	img, err := a.Images(f.ctx, f.db, r, "after-approval", true)
	must(t, err)
	if len(img) != 1 || !bytes.Equal(img[0].Data, synthetic(2)) {
		t.Fatal("expired bound image lost")
	}
	if _, err := a.Images(f.ctx, f.db, async, "", true); err != nil {
		t.Fatal("queued image lost", err)
	}
	must(t, f.db.Exec("UPDATE harness_runs SET status='succeeded'").Error)
	must(t, f.db.Exec("UPDATE api_workflow_runs SET status='failed'").Error)
	f.now = f.now.Add(time.Minute)
	must(t, a.Cleanup(f.ctx, f.db, 10))
	if len(f.mem.data) != 0 {
		t.Fatal("objects not reclaimed", len(f.mem.data))
	}
	views, err := a.ForRun(f.db, r)
	must(t, err)
	if len(views) != 1 || !views[0].Expired {
		t.Fatal("expired placeholder missing")
	}
	if _, err := a.Images(f.ctx, f.db, r, "after-approval", true); !errors.Is(err, a.ErrDenied) {
		t.Fatal("removed image still available")
	}
}

// Test only an explicit loopback instance with a fresh, random test bucket.
func TestChatImageMinIO(t *testing.T) {
	if os.Getenv("FLOQEX_TEST_MINIO_ADDR") == "" {
		t.Skip("set FLOQEX_TEST_MINIO_ADDR for an isolated loopback MinIO")
	}
	f := setup(t)
	addr := os.Getenv("FLOQEX_TEST_MINIO_ADDR")
	host, _, err := net.SplitHostPort(addr)
	user, secret := os.Getenv("FLOQEX_TEST_MINIO_USER"), os.Getenv("FLOQEX_TEST_MINIO_SECRET")
	if err != nil || host != "127.0.0.1" || user == "" || secret == "" {
		t.Fatal("invalid test MinIO environment")
	}
	bucket := "chat-test-" + strings.ToLower(rand.Text())
	t.Setenv("APPENV_MINIO.ENDPOINT", addr)
	t.Setenv("APPENV_MINIO.ACCESS_KEY", user)
	t.Setenv("APPENV_MINIO.SECRET_KEY", secret)
	t.Setenv("APPENV_MINIO.BUCKET", bucket)
	t.Setenv("APPENV_MINIO.SECURE", "false")
	storage.InitMinio()
	core := (storage.Disk{}).GetClient().(*minio.Core)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	exists, err := core.Client.BucketExists(ctx, bucket)
	must(t, err)
	if !exists {
		must(t, core.Client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}))
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		for obj := range core.Client.ListObjects(cleanup, bucket, minio.ListObjectsOptions{Recursive: true, Prefix: "chat-inputs/"}) {
			if obj.Err != nil {
				t.Error(obj.Err)
				return
			}
			if err := core.Client.RemoveObject(cleanup, bucket, obj.Key, minio.RemoveObjectOptions{}); err != nil {
				t.Error(err)
			}
		}
		if err := core.Client.RemoveBucket(cleanup, bucket); err != nil {
			t.Error(err)
		}
	}()
	f.ctx = ctx
	input := f.upload(t, f.web, 3)
	body, typ, err := a.Preview(ctx, f.db, f.web, input.FileID)
	must(t, err)
	if typ != "image/png" || !bytes.Equal(body, synthetic(3)) {
		t.Fatal("private content mismatch")
	}
	const original = "synthetic private text"
	doc, err := a.UploadNamed(ctx, f.db, f.web, "sample.txt", []byte(original), "text/plain")
	must(t, err)
	originalBytes, meta, err := a.Content(ctx, f.db, f.web, doc.FileID)
	must(t, err)
	if string(originalBytes) != original || meta.Name != "sample.txt" || meta.TextBytes != 0 || meta.Type != "file" {
		t.Fatal("document download should only include the original bytes")
	}
	var rows []model.File
	must(t, f.db.Where("file_id IN ?", []string{input.FileID, doc.FileID}).Find(&rows).Error)
	if len(rows) != 2 {
		t.Fatal("expected one object per attachment")
	}
	f.now = f.now.Add(time.Hour)
	duplicate := f.upload(t, f.web, 3)
	if duplicate.FileID == input.FileID {
		t.Fatal("expected independent handles")
	}
	objects := 0
	for obj := range core.Client.ListObjects(ctx, bucket, minio.ListObjectsOptions{Recursive: true, Prefix: "chat-inputs/"}) {
		must(t, obj.Err)
		objects++
	}
	if objects != 2 {
		t.Fatalf("one image and one document used %d objects", objects)
	}
	for _, row := range rows {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/"+bucket+"/"+row.ObjectKey, nil)
		must(t, err)
		res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		must(t, err)
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Fatal("anonymous access was not denied")
		}
	}
	f.now = f.now.Add(23 * time.Hour)
	must(t, a.Cleanup(ctx, f.db, 8))
	body, _, err = a.Preview(ctx, f.db, f.web, duplicate.FileID)
	if err != nil || !bytes.Equal(body, synthetic(3)) {
		t.Fatal("shared object removed before last expiry", err)
	}
	f.now = f.now.Add(time.Hour)
	must(t, a.Cleanup(ctx, f.db, 8))
	for _, row := range rows {
		_, err = core.Client.StatObject(ctx, bucket, row.ObjectKey, minio.StatObjectOptions{})
		if minio.ToErrorResponse(err).Code != "NoSuchKey" {
			t.Fatal("expired object still present")
		}
	}
}
