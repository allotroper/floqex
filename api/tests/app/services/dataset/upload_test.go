package dataset_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/http/jobs/listen_document_indexing"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/app/models/core_dataset_document"
	"github.com/allotroper/floqex/api/app/models/core_dataset_process_rule"
	"github.com/allotroper/floqex/api/app/models/upload_storage"
	"github.com/allotroper/floqex/api/app/services/dataset"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/extractor"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/queue"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type indexingQueue struct {
	queue.Driver
	t      *testing.T
	jobs   []listen_document_indexing.ListenDocumentIndexingJob
	reject bool
}

func (q *indexingQueue) Push(msg map[string]any, name, batch *string) string {
	var job listen_document_indexing.ListenDocumentIndexingJob
	if *name != "indexing" || json.Unmarshal([]byte(msg["container"].(string)), &job) != nil {
		q.t.Fatal("invalid indexing message")
	}
	doc := core_dataset_document.Get(job.Document.ID)
	if doc.Batch != *batch || doc.ProcessRuleId != job.Document.ProcessRule.ID ||
		core_dataset.Get(job.Dataset.ID).Name == "" || doc.IndexStatus != "waiting" {
		q.t.Fatal("dispatched before the import was saved")
	}
	if q.reject {
		return ""
	}
	q.jobs = append(q.jobs, job)
	// A fast worker can acknowledge parsing before Dispatch returns.
	if err := database.DB.Model(&doc).UpdateColumn("index_status", "parsing").Error; err != nil {
		q.t.Fatal(err)
	}
	return *batch
}

func TestDatasetImport(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("APPENV_DEEPCORE.DISK_DRIVER", "local")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	oldDB, oldQ, oldNode := database.DB, queue.Connector, snowflake.Node
	t.Cleanup(func() { database.DB, queue.Connector, snowflake.Node = oldDB, oldQ, oldNode; conn.Close() })
	q := &indexingQueue{t: t}
	database.DB, queue.Connector = db, &queue.Service{Driver: q}
	snowflake.InitSnowflakeNode()
	tables := []any{&core_dataset.CoreDataset{}, &core_dataset_document.CoreDatasetDocument{}, &core_dataset_process_rule.CoreDatasetProcessRule{}}
	if err := db.AutoMigrate(append(tables, &upload_storage.UploadStorage{})...); err != nil {
		t.Fatal(err)
	}
	user, hash := "42", "hash"
	save := func(path, data string) string {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		f := upload_storage.UploadStorage{WorkspaceId: "1", UserId: &user, Type: "datasets", UploadFile: extractor.UploadFile{
			Hash: &hash, Name: "资料." + path, Path: path, Extension: strings.Split(path, ".")[1], FileSize: int64(len(data)),
		}}
		if err := db.Create(&f).Error; err != nil {
			t.Fatal(err)
		}
		return f.ID
	}
	const source = extractor.StorageUploadStorage
	const method = store.IndexingMethodExpensive
	const original = "%PDF-1.7\n%%EOF"
	rule := knowledge.ProcessRule{Mode: knowledge.ModeAutomatic}
	pdfID := save("sample.pdf", original)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			io.WriteString(w, `{"status":"partial_success","document":{"md_content":"partial"}}`)
			return
		}
		io.WriteString(w, `{"status":"success","document":{"md_content":"订单编号 672890 服务期限 三十天"}}`)
	}))
	defer server.Close()
	t.Setenv("APPENV_DEEPCORE.DOCLING_URL", server.URL)
	ctx := t.Context()
	create := func(space, owner string) (core_dataset.CoreDataset, core_dataset_document.CoreDatasetDocument, error) {
		return dataset.InitDatasetWithDocument(ctx, space, owner, source, pdfID, method, "", "", rule, knowledge.RetrievalMethod{})
	}
	for _, scope := range [][2]string{{"2", user}, {"1", "43"}} {
		if _, _, err := create(scope[0], scope[1]); !errors.Is(err, exceptions.ErrCoreUploadStorageNotReady) {
			t.Fatalf("unauthorized import: %v", err)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("unauthorized conversion")
	}
	if _, _, err := create("1", user); err == nil {
		t.Fatal("partial conversion accepted")
	}
	checkEmpty := func() {
		t.Helper()
		for _, table := range tables {
			var count int64
			if err := db.Model(table).Count(&count).Error; err != nil || count != 0 {
				t.Fatalf("unexpected rows for %T: %d %v", table, count, err)
			}
		}
		if len(q.jobs) != 0 {
			t.Fatal("dispatched failed import")
		}
	}
	checkEmpty()
	file, err := dataset.PrepareUpload(ctx, "1", user, source, pdfID)
	if err != nil || file.Extension != "md" || file.Path == "sample.pdf" {
		t.Fatalf("prepare failed: %+v %v", file, err)
	}
	docs, total, err := dataset.IndexingPreview("1", nil, extractor.ExtractContainer{StorageType: source, UploadFile: &file}, rule, method)
	if err != nil || total != 1 || docs[0].PageContent != "订单编号 672890 服务期限 三十天" {
		t.Fatalf("preview mismatch: %+v %v", docs, err)
	}
	if err := db.Exec("CREATE TRIGGER fail_doc BEFORE INSERT ON core_dataset_documents BEGIN SELECT RAISE(ABORT,'test'); END").Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := create("1", user); err == nil {
		t.Fatal("insert failure ignored")
	}
	checkEmpty()
	if err := db.Exec("DROP TRIGGER fail_doc").Error; err != nil {
		t.Fatal(err)
	}
	ds, doc, err := create("1", user)
	if err != nil || len(q.jobs) != 1 || calls.Load() != 2 {
		t.Fatalf("conversion not reused or dispatch failed: %v", err)
	}
	sent := q.jobs[0].Document
	if sent.UploadFile.Path != file.Path || sent.UploadFile.Extension != "md" || sent.DataSource.SourceId != pdfID ||
		doc.Name != "资料.sample.pdf" || core_dataset_document.Get(doc.ID).IndexStatus != "parsing" {
		t.Fatal("invalid import or worker state overwritten")
	}
	if b, err := os.ReadFile("sample.pdf"); err != nil || string(b) != original {
		t.Fatal("source changed")
	}
	savedRule, err := dataset.GetDatasetProcessRule(ds)
	if err != nil || savedRule.ID != doc.ProcessRuleId {
		t.Fatal("rule not persisted")
	}
	appendDoc := func(id string) (core_dataset_document.CoreDatasetDocument, error) {
		return dataset.CreateDocument(ctx, "1", user, ds, source, id, savedRule)
	}
	next, err := appendDoc(save("scan.png", "\x89PNG\r\n\x1a\n"))
	if err != nil || len(q.jobs) != 2 || calls.Load() != 3 || next.Position != 2 || q.jobs[1].Document.UploadFile.Extension != "md" {
		t.Fatalf("append without preview failed: %v", err)
	}
	q.reject = true
	failed, err := appendDoc(save("data.csv", "a,1\n"))
	if err == nil || core_dataset_document.Get(failed.ID).IndexStatus != "failed" || calls.Load() != 3 {
		t.Fatal("queue failure or local CSV path not handled")
	}
}
