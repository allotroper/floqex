package files_test

import (
	"context"
	"crypto/rand"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/services/harness/files"
	storage "github.com/allotroper/floqex/api/library/storage/minio"
	"github.com/minio/minio-go/v7"
)

// Only use disposable loopback MinIO instances. This opt-in check never reads
// the application's deployment credentials or writes into an existing bucket.
func TestHarnessFileMinIO(t *testing.T) {
	addr := os.Getenv("FLOQEX_TEST_MINIO_ADDR")
	if addr == "" {
		t.Skip("set FLOQEX_TEST_MINIO_ADDR for an isolated loopback MinIO")
	}
	host, _, err := net.SplitHostPort(addr)
	user, secret := os.Getenv("FLOQEX_TEST_MINIO_USER"), os.Getenv("FLOQEX_TEST_MINIO_SECRET")
	if err != nil || host != "127.0.0.1" || user == "" || secret == "" {
		t.Fatal("loopback address and explicit test credentials required")
	}
	bucket := "harness-test-" + strings.ToLower(rand.Text())
	t.Setenv("APPENV_MINIO.ENDPOINT", addr)
	t.Setenv("APPENV_MINIO.ACCESS_KEY", user)
	t.Setenv("APPENV_MINIO.SECRET_KEY", secret)
	t.Setenv("APPENV_MINIO.BUCKET", bucket)
	t.Setenv("APPENV_MINIO.SECURE", "false")
	storage.InitMinio()
	client := (storage.Disk{}).GetClient().(*minio.Core).Client
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	// The API initializes MinIO only once. Subsequent -count passes need
	// their own bucket even though they reuse the same test client.
	exists, err := client.BucketExists(ctx, bucket)
	if err != nil {
		t.Fatal(err)
	}
	if !exists {
		if err := client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		for entry := range client.ListObjects(cleanup, bucket, minio.ListObjectsOptions{Prefix: "harness/v1/", Recursive: true}) {
			if entry.Err != nil {
				t.Error(entry.Err)
				return
			}
			if err := client.RemoveObject(cleanup, bucket, entry.Key, minio.RemoveObjectOptions{}); err != nil {
				t.Error(err)
			}
		}
		if err := client.RemoveBucket(cleanup, bucket); err != nil {
			t.Error(err)
		}
	})

	db, _, _ := setup(t)
	s, err := files.NewMinIO(db)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.WriteOperation(ctx, owner, "101", "reports/私有.txt", 0, []byte("private"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, s, first.Path, 1, "updated")
	write(t, s, "empty", 0, "")
	if got, err := s.Receipt(ctx, owner, "101"); err != nil || got != first {
		t.Fatalf("MinIO receipt: %v %v", got, err)
	}
	if f, b, err := s.Read(ctx, owner, first.Path, 1); err != nil || f != first || string(b) != "private" {
		t.Fatalf("immutable MinIO version: %v %v", f, err)
	}
	count := 0
	for entry := range client.ListObjects(ctx, bucket, minio.ListObjectsOptions{Recursive: true}) {
		if entry.Err != nil {
			t.Fatal(entry.Err)
		}
		if !strings.HasPrefix(entry.Key, "harness/v1/11/22/33/") || strings.Contains(entry.Key, "reports") {
			t.Fatal("unexpected MinIO key")
		}
		anon := http.Client{Timeout: 5 * time.Second}
		resp, err := anon.Get("http://" + addr + "/" + bucket + "/" + entry.Key)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("anonymous read status %d", resp.StatusCode)
		}
		count++
	}
	if count != 3 {
		t.Fatalf("expected three private objects, got %d", count)
	}
}
