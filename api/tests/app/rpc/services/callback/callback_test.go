package callback_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_dataset_document"
	"github.com/allotroper/floqex/api/app/models/core_dataset_document_segment"
	pb "github.com/allotroper/floqex/api/app/rpc/pb/server/callback"
	"github.com/allotroper/floqex/api/app/rpc/services/callback"
	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/cache"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/document"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type indexingCache struct {
	cache.Store
	forgot []string
}

func (c *indexingCache) Forget(key string) { c.forgot = append(c.forgot, key) }

func TestDocumentIndexingCallbacks(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	if err := db.AutoMigrate(&core_dataset_document.CoreDatasetDocument{}, &core_dataset_document_segment.CoreDatasetDocumentSegment{}); err != nil {
		t.Fatal(err)
	}
	oldDB, oldCache, oldTZ, oldNode := database.DB, cache.Cache, app.Timezone, snowflake.Node
	t.Cleanup(func() { database.DB, cache.Cache, app.Timezone, snowflake.Node = oldDB, oldCache, oldTZ, oldNode })
	store := &indexingCache{}
	database.DB, cache.Cache, app.Timezone = db, &cache.Service{Store: store}, time.UTC
	snowflake.InitSnowflakeNode()

	s := &callback.Service{}
	const owner = "42"
	const valid = `[{"document_id":"2","dataset_id":"5","user_id":"42","index_node_id":"node","content":"文档"}]`
	create := func(t *testing.T, id string) {
		t.Helper()
		store.forgot = nil
		doc := core_dataset_document.CoreDatasetDocument{
			BaseModel: models.BaseModel{ID: id}, UserId: owner, WorkspaceId: "4", DatasetId: "5", IndexStatus: "waiting",
		}
		if err := db.Create(&doc).Error; err != nil {
			t.Fatal(err)
		}
	}
	update := func(t *testing.T, id, status string, tokens int64, wantOK bool) {
		t.Helper()
		resp, err := s.UpdateDocumentStatus(t.Context(), &pb.UpdateDocumentStatusRequest{
			DocumentId: id, UserId: owner, Status: status, Tokens: tokens,
		})
		if (err == nil && resp.GetStatus() == 0) != wantOK {
			t.Fatalf("status %q, response %v, err %v", status, resp, err)
		}
	}

	t.Run("failed", func(t *testing.T) {
		create(t, "1")
		update(t, "1", "parsing", 0, true)
		update(t, "1", "failed", 0, true)
		update(t, "1", "failed", 0, true)
		update(t, "1", "done", 1, false)
		doc := core_dataset_document.Get("1")
		if doc.IndexStatus != "failed" || doc.ProcessRunAt == nil || doc.ProcessDoneAt == nil || doc.Tokens != nil {
			t.Fatal("failure was not persisted")
		}
		if len(store.forgot) != 1 || store.forgot[0] != fmt.Sprintf(document.DocumentIndexingCacheKeyPrefix, "1") {
			t.Fatal("failure did not release its indexing key exactly once")
		}
	})

	t.Run("segments", func(t *testing.T) {
		create(t, "2")
		if _, err := s.UpdateDocumentStatus(t.Context(), &pb.UpdateDocumentStatusRequest{
			DocumentId: "2", UserId: "other", Status: "parsing",
		}); err == nil {
			t.Fatal("wrong user could start indexing")
		}
		update(t, "2", "parsing", 0, true)
		update(t, "2", "indexing", 0, false)
		write := func(data string, wantOK bool) {
			t.Helper()
			resp, err := s.CreateDocumentSegments(t.Context(), &pb.CreateDocumentSegmentsRequest{
				DocumentId: "2", UserId: owner, Segments: data,
			})
			if (err == nil && resp.GetStatus() == 0) != wantOK {
				t.Fatalf("segment callback response %v, err %v", resp, err)
			}
		}
		for _, bad := range []string{
			"[]", "null", "invalid", strings.Replace(valid, "文档", " ", 1),
			strings.Replace(valid, "5", "9", 1), strings.Replace(valid, "42", "99", 1),
		} {
			write(bad, false)
		}
		if err := db.Exec("CREATE TRIGGER fail_segment BEFORE INSERT ON core_dataset_document_segments WHEN NEW.index_node_id = 'fail' BEGIN SELECT RAISE(ABORT, 'test'); END").Error; err != nil {
			t.Fatal(err)
		}
		second := strings.Replace(valid, `"node"`, `"fail"`, 1)
		write(valid[:len(valid)-1]+","+second[1:], false)
		if len(core_dataset_document_segment.All()) != 0 || core_dataset_document.Get("2").WordCount != nil {
			t.Fatal("rejected payload changed document or segments")
		}
		write(valid, true)
		write(valid, false)
		update(t, "2", "indexing", 0, true)
		update(t, "2", "done", 6, true)
		update(t, "2", "done", 0, true)
		update(t, "2", "failed", 0, false)
		update(t, "2", "parsing", 0, false)
		write(valid, false)
		doc := core_dataset_document.Get("2")
		if doc.IndexStatus != "done" || doc.Tokens == nil || *doc.Tokens != 6 || doc.WordCount == nil || *doc.WordCount != 2 || doc.ProcessDoneAt == nil || len(store.forgot) != 1 {
			t.Fatal("duplicate callbacks modified the completed document")
		}
		segs := core_dataset_document_segment.All()
		if len(segs) != 1 || segs[0].WorkspaceId != "4" || segs[0].Content != "文档" {
			t.Fatal("incorrect persisted segment")
		}
	})

	t.Run("out-of-order", func(t *testing.T) {
		create(t, "3")
		update(t, "3", "done", 1, false)
		if err := db.Exec("UPDATE core_dataset_documents SET index_status='indexing' WHERE id=3").Error; err != nil {
			t.Fatal(err)
		}
		update(t, "3", "done", 1, false)
		if core_dataset_document.Get("3").IndexStatus != "indexing" || len(store.forgot) != 0 {
			t.Fatal("unstarted document incorrectly completed")
		}
	})

	t.Run("storage-error", func(t *testing.T) {
		create(t, "4")
		update(t, "4", "parsing", 0, true)
		if err := db.Exec("CREATE TRIGGER fail_status BEFORE UPDATE ON core_dataset_documents WHEN NEW.id = 4 BEGIN SELECT RAISE(ABORT, 'test'); END").Error; err != nil {
			t.Fatal(err)
		}
		update(t, "4", "failed", 0, false)
		if core_dataset_document.Get("4").IndexStatus != "parsing" || len(store.forgot) != 0 {
			t.Fatal("failed status write released the indexing key")
		}
	})
}
