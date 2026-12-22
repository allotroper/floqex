package skills_test

import (
	"context"
	"crypto/rand"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/services/skills"
	storage "github.com/allotroper/floqex/api/library/storage/minio"
	"github.com/minio/minio-go/v7"
)

func TestSkillMinIO(t *testing.T) {
	addr := os.Getenv("FLOQEX_TEST_MINIO_ADDR")
	if addr == "" {
		t.Skip("set FLOQEX_TEST_MINIO_ADDR for isolated MinIO")
	}
	host, _, err := net.SplitHostPort(addr)
	user, secret := os.Getenv("FLOQEX_TEST_MINIO_USER"), os.Getenv("FLOQEX_TEST_MINIO_SECRET")
	if err != nil || host != "127.0.0.1" || user == "" || secret == "" {
		t.Fatal("isolated loopback MinIO and test credentials required")
	}
	bucket := "skills-test-" + strings.ToLower(rand.Text())
	t.Setenv("APPENV_MINIO.ENDPOINT", addr)
	t.Setenv("APPENV_MINIO.ACCESS_KEY", user)
	t.Setenv("APPENV_MINIO.SECRET_KEY", secret)
	t.Setenv("APPENV_MINIO.BUCKET", bucket)
	t.Setenv("APPENV_MINIO.SECURE", "false")
	storage.InitMinio()
	cl := (storage.Disk{}).GetClient().(*minio.Core).Client
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	exists, err := cl.BucketExists(ctx, bucket)
	if err != nil {
		t.Fatal(err)
	}
	if !exists {
		if err = cl.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for obj := range cl.ListObjects(cleanup, bucket, minio.ListObjectsOptions{Prefix: "skills/", Recursive: true}) {
			if obj.Err != nil {
				t.Error(obj.Err)
				return
			}
			if err := cl.RemoveObject(cleanup, bucket, obj.Key, minio.RemoveObjectOptions{}); err != nil {
				t.Error(err)
			}
		}
		if err := cl.RemoveBucket(cleanup, bucket); err != nil {
			t.Error(err)
		}
	})
	f := setup(t)
	db := f.db.WithContext(ctx)
	s, err := skills.MemberLibrary(db, "10", "22").Create(skills.Personal, skills.Content{Name: "private", Description: "unit", Body: "private body", Files: map[string]string{"references/doc.md": "evidence"}})
	if err != nil {
		t.Fatal(err)
	}
	s, err = skills.MemberLibrary(db, "10", "22").Publish(s.ID, s.Revision)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := skills.Resolve(db, "10", "22", []skills.Binding{{SkillID: s.ID, VersionID: s.VersionID}}, true)
	if err != nil || len(resolved) != 1 || resolved[0].Body != "private body" || resolved[0].Files["references/doc.md"] != "evidence" {
		t.Fatal("MinIO resolution failed", err)
	}
	sys := skills.SystemLibrary(db)
	draft, err := sys.Create("", skills.Content{Name: "shared", Description: "unit", Body: "platform release"})
	if err != nil {
		t.Fatal(err)
	}
	shared, err := sys.Publish(draft.ID, draft.Revision)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err = skills.Resolve(db, "11", "23", []skills.Binding{{SkillID: shared.ID, VersionID: shared.VersionID}}, false)
	if err != nil || len(resolved) != 1 || resolved[0].Body != "platform release" {
		t.Fatal("system object not available across workspaces", err)
	}
	admin := skills.WorkspaceAdminLibrary(db, "10")
	draft, err = admin.Create("", skills.Content{Name: "team", Description: "unit", Body: "team release"})
	if err != nil {
		t.Fatal(err)
	}
	team, err := admin.Publish(draft.ID, draft.Revision)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err = skills.Resolve(db, "10", "22", []skills.Binding{{SkillID: team.ID, VersionID: team.VersionID}}, false)
	if err != nil || len(resolved) != 1 || resolved[0].Body != "team release" {
		t.Fatal("admin-created team release unavailable to a member", err)
	}
	expected := map[string]bool{
		"skills/10/personal/22/" + s.ID + "/" + s.VersionID:        true,
		"skills/0/builtin/0/" + shared.ID + "/" + shared.VersionID: true,
		"skills/10/workspace/0/" + team.ID + "/" + team.VersionID:  true,
	}
	for obj := range cl.ListObjects(ctx, bucket, minio.ListObjectsOptions{Recursive: true}) {
		if obj.Err != nil || !expected[obj.Key] {
			t.Fatal("unexpected skill object", obj.Err)
		}
		anon := http.Client{Timeout: 5 * time.Second}
		resp, err := anon.Get("http://" + addr + "/" + bucket + "/" + obj.Key)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatal("anonymous read allowed")
		}
		delete(expected, obj.Key)
	}
	if len(expected) != 0 {
		t.Fatal("missing immutable packages")
	}
}
