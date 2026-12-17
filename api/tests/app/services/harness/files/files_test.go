package files_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/models/harnessfile"
	"github.com/allotroper/floqex/api/app/services/harness/files"
	"github.com/allotroper/floqex/api/database/migrations"
	"github.com/allotroper/floqex/api/library/migrate"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var owner = files.Scope{WorkspaceID: "11", UserID: "22", RunID: "33"}

type objects struct {
	mu                sync.Mutex
	data              map[string][]byte
	afterPut          func()
	putErr, deleteErr error
}

func (o *objects) Put(ctx context.Context, key string, content []byte) error {
	if o.putErr != nil {
		return o.putErr
	}
	o.mu.Lock()
	if _, ok := o.data[key]; ok {
		o.mu.Unlock()
		return errors.New("immutable object overwritten")
	}
	o.data[key] = bytes.Clone(content)
	o.mu.Unlock()
	if o.afterPut != nil {
		o.afterPut()
	}
	return nil
}

func (o *objects) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	b, ok := o.data[key]
	if !ok {
		return nil, errors.New("missing object")
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (o *objects) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if o.deleteErr != nil {
		return o.deleteErr
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.data, key)
	return nil
}

func database(t *testing.T) *gorm.DB {
	t.Helper()
	old := snowflake.Node
	snowflake.InitSnowflakeNode()
	t.Cleanup(func() { snowflake.Node = old })
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { conn.Close() })
	return db
}

func setup(t *testing.T) (*gorm.DB, *objects, *files.Service) {
	t.Helper()
	db := database(t)
	if err := db.AutoMigrate(&harnessfile.Version{}); err != nil {
		t.Fatal(err)
	}
	store := &objects{data: make(map[string][]byte)}
	return db, store, files.New(db, store)
}

func write(t *testing.T, s *files.Service, path string, base int64, text string) files.File {
	t.Helper()
	f, err := s.Write(t.Context(), owner, path, base, []byte(text))
	if err != nil || f.Path != path || f.Version != base+1 || f.Size != int64(len(text)) || f.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(text))) {
		t.Fatalf("write %q: %+v %v", path, f, err)
	}
	return f
}

func TestHarnessFileIsolationAndVersions(t *testing.T) {
	t.Run("bounds", func(t *testing.T) {
		db, store, _ := setup(t)
		var logs bytes.Buffer
		tracing := logger.New(log.New(&logs, "", 0), logger.Config{LogLevel: logger.Info})
		s := files.New(db.Session(&gorm.Session{Logger: tracing}), store)
		ctx := t.Context()
		path := strings.Repeat("隐", files.MaxPathBytes/3) + "x"
		tooLong := path + "x"
		if _, err := s.Write(ctx, owner, tooLong, 0, nil); !errors.Is(err, files.ErrInvalidPath) {
			t.Fatalf("oversized UTF-8 path accepted: %v", err)
		}
		if _, _, err := s.Read(ctx, owner, tooLong, 0); !errors.Is(err, files.ErrInvalidPath) {
			t.Fatalf("oversized UTF-8 path read: %v", err)
		}
		content := make([]byte, files.MaxFileBytes+1)
		if _, err := s.Write(ctx, owner, path, 0, content); !errors.Is(err, files.ErrTooLarge) || len(store.data) != 0 {
			t.Fatalf("oversized object reached storage: %v", err)
		}
		f, err := s.Write(ctx, owner, path, 0, content[:files.MaxFileBytes])
		if err != nil || f.Size != files.MaxFileBytes {
			t.Fatalf("rejected exact file limit: %v", err)
		}
		injected := db.Exec("UPDATE harness_file_versions SET size = ? WHERE run_id = ?", files.MaxFileBytes+1, owner.RunID)
		if injected.Error != nil || injected.RowsAffected != 1 {
			t.Fatalf("could not inject invalid length: %v", injected.Error)
		}
		if _, b, err := s.Read(ctx, owner, path, 0); !errors.Is(err, files.ErrTooLarge) || b != nil {
			t.Fatalf("trusted oversized persisted length: %v", err)
		}
		if strings.Contains(logs.String(), path) {
			t.Fatal("SQL logs exposed a private path")
		}
	})
	_, store, s := setup(t)
	ctx := t.Context()
	for _, path := range []string{"", ".", "..", "/private", "a/../b", "a/./b", "a//b", "a/", "a\\..\\b", "C:/tmp", "https://example.invalid/a", "a\x00b", "a\nb", "a\xff"} {
		if _, err := s.Write(ctx, owner, path, 0, nil); !errors.Is(err, files.ErrInvalidPath) {
			t.Fatalf("accepted path %q: %v", path, err)
		}
		if _, _, err := s.Read(ctx, owner, path, 0); !errors.Is(err, files.ErrInvalidPath) {
			t.Fatalf("read path %q: %v", path, err)
		}
	}
	const path = "资料/a.md"
	for _, scope := range []files.Scope{{}, {WorkspaceID: "11", UserID: "022", RunID: "33"}, {WorkspaceID: "11", UserID: "22", RunID: "../33"}} {
		if _, err := s.Write(ctx, scope, path, 0, nil); !errors.Is(err, files.ErrInvalidScope) {
			t.Fatalf("accepted scope %+v: %v", scope, err)
		}
	}
	if len(store.data) != 0 {
		t.Fatal("invalid writes reached object store")
	}
	first := write(t, s, path, 0, "first")
	latest := write(t, s, path, 1, "新版本")
	for _, base := range []int64{0, 1, 3} {
		if _, err := s.Write(ctx, owner, path, base, nil); !errors.Is(err, files.ErrConflict) {
			t.Fatalf("wrong base %d: %v", base, err)
		}
	}
	if len(store.data) != 2 {
		t.Fatal("failed precondition produced objects")
	}
	for key := range store.data {
		if !strings.HasPrefix(key, "harness/v1/11/22/33/") || strings.Contains(key, "资料") {
			t.Fatalf("unexpected object key %s", key)
		}
	}
	for _, scope := range []files.Scope{
		{WorkspaceID: "99", UserID: "22", RunID: "33"},
		{WorkspaceID: "11", UserID: "99", RunID: "33"},
		{WorkspaceID: "11", UserID: "22", RunID: "99"},
	} {
		if _, _, err := s.Read(ctx, scope, path, 1); !errors.Is(err, files.ErrNotFound) {
			t.Fatalf("read across scopes: %v", err)
		}
		if items, err := s.List(ctx, scope); err != nil || len(items) != 0 {
			t.Fatalf("list across scopes: %v %v", items, err)
		}
		if _, err := s.Write(ctx, scope, path, latest.Version, nil); !errors.Is(err, files.ErrConflict) {
			t.Fatalf("updated across scopes: %v", err)
		}
		if _, err := s.Write(ctx, scope, path, 0, []byte("private")); err != nil {
			t.Fatal(err)
		}
	}
	if f, b, err := s.Read(ctx, owner, path, 1); err != nil || f != first || string(b) != "first" {
		t.Fatalf("old version changed: %+v %v", f, err)
	}
	if f, b, err := s.Read(ctx, owner, path, 0); err != nil || f != latest || string(b) != "新版本" {
		t.Fatalf("wrong head: %+v %v", f, err)
	}
	if list, err := s.List(ctx, owner); err != nil || len(list) != 1 || list[0] != latest {
		t.Fatalf("wrong private list: %+v %v", list, err)
	}
}

func TestHarnessFileOperationReceipt(t *testing.T) {
	db, store, s := setup(t)
	ctx := t.Context()
	const path = "sandbox/report.md"
	data := []byte("same bytes")
	for _, id := range []string{"", "0", "-1", "01", "1/2", "9223372036854775808"} {
		if _, err := s.WriteOperation(ctx, owner, id, path, 0, data); !errors.Is(err, files.ErrInvalidOperationID) {
			t.Fatalf("accepted invalid operation %q: %v", id, err)
		}
		if _, err := s.Receipt(ctx, owner, id); !errors.Is(err, files.ErrInvalidOperationID) {
			t.Fatalf("read invalid operation %q: %v", id, err)
		}
	}
	write(t, s, path, 0, string(data))
	if _, err := s.Receipt(ctx, owner, "41"); !errors.Is(err, files.ErrNotFound) {
		t.Fatalf("unrelated content used as receipt: %v", err)
	}
	if _, err := s.WriteOperation(ctx, owner, "41", path, 0, data); !errors.Is(err, files.ErrConflict) {
		t.Fatalf("stale base accepted: %v", err)
	}
	written, err := s.WriteOperation(ctx, owner, "41", path, 1, data)
	if err != nil || written.Version != 2 {
		t.Fatalf("operation write: %+v %v", written, err)
	}
	if f, err := s.WriteOperation(ctx, owner, "42", path, 2, data); err != nil || f.Version != 3 {
		t.Fatalf("identical content collapsed two operations: %+v %v", f, err)
	}
	recovered := files.New(db, store)
	if f, err := recovered.Receipt(ctx, owner, "41"); err != nil || f != written {
		t.Fatalf("wrong receipt after restart: %+v %v", f, err)
	}
	if f, err := recovered.WriteOperation(ctx, owner, "41", path, 1, data); err != nil || f != written {
		t.Fatalf("retry changed receipt: %+v %v", f, err)
	}
	for _, mutation := range []struct {
		path    string
		base    int64
		content string
	}{{path, 1, "other data"}, {path, 3, string(data)}, {"other", 0, string(data)}} {
		if _, err := recovered.WriteOperation(ctx, owner, "41", mutation.path, mutation.base, []byte(mutation.content)); !errors.Is(err, files.ErrConflict) {
			t.Fatalf("reused operation for different input: %v", err)
		}
	}
	if len(store.data) != 3 {
		t.Fatal("duplicate operation published another object")
	}
	for _, other := range []files.Scope{
		{WorkspaceID: "99", UserID: "22", RunID: "33"},
		{WorkspaceID: "11", UserID: "99", RunID: "33"},
		{WorkspaceID: "11", UserID: "22", RunID: "99"},
	} {
		if _, err := recovered.Receipt(ctx, other, "41"); !errors.Is(err, files.ErrNotFound) {
			t.Fatalf("read another scope's receipt: %v", err)
		}
		if f, err := recovered.WriteOperation(ctx, other, "41", path, 0, data); err != nil || f.Version != 1 {
			t.Fatalf("conflict across scopes: %v", err)
		}
	}
	clear(store.data)
	if _, err := recovered.Receipt(ctx, owner, "41"); err == nil || errors.Is(err, files.ErrNotFound) {
		t.Fatalf("missing persisted object could authorize retry: %v", err)
	}
}

func TestHarnessFileConcurrentWrites(t *testing.T) {
	db, store, s := setup(t)
	write(t, s, "report", 0, "base")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ready := make(chan struct{}, 2)
	release := make(chan struct{})
	store.afterPut = func() {
		ready <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
		}
	}
	results := make(chan error, 2)
	for _, body := range []string{"writer 1", "writer 2"} {
		go func() {
			_, err := files.New(db, store).Write(ctx, owner, "report", 1, []byte(body))
			results <- err
		}()
	}
	// Both writers have passed their initial head check before either commits.
	for range 2 {
		select {
		case <-ready:
		case <-ctx.Done():
		}
	}
	close(release)
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, files.ErrConflict) || b == nil && errors.Is(a, files.ErrConflict)) {
		t.Fatalf("expected one success and one conflict: %v, %v", a, b)
	}
	f, data, err := s.Read(ctx, owner, "report", 0)
	if err != nil || f.Version != 2 || (string(data) != "writer 1" && string(data) != "writer 2") || len(store.data) != 2 {
		t.Fatalf("winner object lost or loser leaked: %+v %v", f, err)
	}
}

func TestHarnessFileIntegrityAndRecovery(t *testing.T) {
	db, store, s := setup(t)
	ctx := t.Context()
	write(t, s, "a", 0, "first")
	write(t, s, "b", 0, "old")
	current := write(t, s, "b", 1, "current")
	write(t, s, "empty", 0, "")
	recovered := files.New(db, store)
	filesSeen := map[string]string{}
	err := recovered.Rebuild(ctx, owner, func(f files.File, b []byte) error {
		if f.Path == "a" {
			write(t, s, "b", 2, "next")
		}
		if f.Path == "b" && f != current {
			t.Fatalf("mixed recovery snapshots: %+v", f)
		}
		filesSeen[f.Path] = string(b)
		return nil
	})
	if err != nil || len(filesSeen) != 3 || filesSeen["a"] != "first" || filesSeen["b"] != "current" || filesSeen["empty"] != "" {
		t.Fatalf("rebuild failed: %v %v", filesSeen, err)
	}
	stop := errors.New("sandbox unavailable")
	if err := s.Rebuild(ctx, owner, func(files.File, []byte) error { return stop }); !errors.Is(err, stop) {
		t.Fatalf("ignored restore failure: %v", err)
	}
	for key, value := range store.data {
		if string(value) != "first" {
			continue
		}
		for _, bad := range []string{"firs", "first!", "other"} {
			store.data[key] = []byte(bad)
			if _, b, err := s.Read(ctx, owner, "a", 0); !errors.Is(err, files.ErrIntegrity) || b != nil {
				t.Fatalf("served corrupt data: %v", err)
			}
			if err := s.Rebuild(ctx, owner, func(files.File, []byte) error { t.Fatal("restored corrupt data"); return nil }); !errors.Is(err, files.ErrIntegrity) {
				t.Fatalf("restore: %v", err)
			}
		}
		return
	}
	t.Fatal("missing test object")
}

// Lose only the commit acknowledgement, leaving the inserted version live.
type lostAckDB struct{ *sql.DB }
type lostAckTx struct{ *sql.Tx }

func (d lostAckDB) BeginTx(ctx context.Context, opts *sql.TxOptions) (gorm.ConnPool, error) {
	tx, err := d.DB.BeginTx(ctx, opts)
	return &lostAckTx{tx}, err
}

func (tx *lostAckTx) Commit() error {
	if err := tx.Tx.Commit(); err != nil {
		return err
	}
	return errors.New("commit acknowledgement lost")
}

func TestHarnessFileStorageFailures(t *testing.T) {
	t.Run("lost-commit-ack", func(t *testing.T) {
		db, store, s := setup(t)
		conn, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		lossy, err := gorm.Open(sqlite.Dialector{Conn: lostAckDB{conn}}, &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := files.New(lossy, store).Write(t.Context(), owner, "report", 0, []byte("committed")); !errors.Is(err, files.ErrCommitUnknown) {
			t.Fatalf("expected uncertain commit: %v", err)
		}
		if f, b, err := s.Read(t.Context(), owner, "report", 0); err != nil || f.Version != 1 || string(b) != "committed" {
			t.Fatalf("cleanup deleted a committed version: %+v %v", f, err)
		}
	})
	db, store, s := setup(t)
	ctx := t.Context()
	write(t, s, "report", 0, "good")
	store.putErr = errors.New("store unreachable")
	if _, err := s.Write(ctx, owner, "report", 1, nil); !errors.Is(err, store.putErr) {
		t.Fatalf("missed upload failure: %v", err)
	}
	store.putErr = nil
	store.afterPut = func() {
		for key, b := range store.data {
			if string(b) == "bad" {
				store.data[key] = nil
			}
		}
	}
	if _, err := s.Write(ctx, owner, "report", 1, []byte("bad")); !errors.Is(err, files.ErrIntegrity) {
		t.Fatalf("published incomplete object: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	defer cancel()
	store.afterPut = cancel
	if _, err := s.Write(canceled, owner, "report", 1, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("ignored cancellation: %v", err)
	}
	store.afterPut = nil
	if err := db.Exec("CREATE TRIGGER reject_file BEFORE INSERT ON harness_file_versions BEGIN SELECT RAISE(ABORT, 'rejected'); END").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write(ctx, owner, "report", 1, nil); err == nil || errors.Is(err, files.ErrConflict) {
		t.Fatalf("lost metadata failure: %v", err)
	}
	if len(store.data) != 1 {
		t.Fatal("failed write left unreferenced objects")
	}
	store.deleteErr = errors.New("object cleanup unavailable")
	if _, err := s.Write(ctx, owner, "report", 1, nil); !errors.Is(err, store.deleteErr) {
		t.Fatalf("ignored cleanup failure: %v", err)
	}
	if f, b, err := s.Read(ctx, owner, "report", 0); err != nil || f.Version != 1 || string(b) != "good" {
		t.Fatalf("damaged prior version: %+v %v", f, err)
	}
}

func TestHarnessFileMigration(t *testing.T) {
	migrations.Initialize()
	db := database(t)
	m := migrate.Migrator{Folder: "../../../../../database/migrations", DB: db, Migrator: db.Migrator()}
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasIndex(&harnessfile.Version{}, "ux_harness_file_version") || !db.Migrator().HasIndex(&harnessfile.Version{}, "ux_harness_file_operation") {
		t.Fatal("missing scoped version or operation index")
	}
	s := files.New(db, &objects{data: make(map[string][]byte)})
	original := write(t, s, "after-migration", 0, "original")
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
	if f, _, err := s.Read(t.Context(), owner, original.Path, original.Version); err != nil || f != original {
		t.Fatalf("repeat upgrade lost data: %+v %v", f, err)
	}
}
