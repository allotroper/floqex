package attachments_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"testing"
	"time"

	model "github.com/allotroper/floqex/api/app/models/attachment"
	a "github.com/allotroper/floqex/api/app/services/attachments"
	"gorm.io/gorm"
)

func TestAttachmentDedup(t *testing.T) {
	f := setup(t)
	first := f.upload(t, f.web, 1)
	held := f.agent(t, 191, "waiting_approval")
	must(t, f.db.Transaction(func(tx *gorm.DB) error { return a.Bind(tx, held, a.Inputs{first}) }))
	f.now = f.now.Add(24 * time.Hour)
	second := f.upload(t, f.web, 1)
	if first.FileID == second.FileID || len(f.mem.data) != 1 {
		t.Fatalf("expected distinct handles and one object, found %d objects", len(f.mem.data))
	}
	next := f.agent(t, 192, "succeeded")
	next.ConversationID = "101"
	if err := a.Bind(f.db, next, a.Inputs{first}); !errors.Is(err, a.ErrDenied) {
		t.Fatal("cross-conversation handle reuse", err)
	}
	must(t, f.db.Transaction(func(tx *gorm.DB) error { return a.Bind(tx, next, a.Inputs{second}) }))
	f.now = f.now.AddDate(0, 0, 29)
	must(t, a.Cleanup(f.ctx, f.db, 10))
	if _, _, err := a.Preview(f.ctx, f.db, f.web, first.FileID); !errors.Is(err, a.ErrExpired) {
		t.Fatal("sharing extended the original preview")
	}
	data, _, err := a.Preview(f.ctx, f.db, f.web, second.FileID)
	must(t, err)
	if !bytes.Equal(data, synthetic(1)) {
		t.Fatal("original expiry removed shared object")
	}
	f.now = f.now.AddDate(0, 0, 1)
	must(t, a.Cleanup(f.ctx, f.db, 10))
	if len(f.mem.data) != 1 {
		t.Fatal("a completed conversation removed a paused task's object")
	}
	var expired model.File
	must(t, f.db.Where("file_id = ?", second.FileID).Take(&expired).Error)
	if expired.Status != model.Deleted || expired.DeletedAt == nil {
		t.Fatal("completed reference did not expire")
	}
	// Expired content is no longer eligible even while held by a paused task.
	third := f.upload(t, f.web, 1)
	if len(f.mem.data) != 2 {
		t.Fatal("expired object reused")
	}
	must(t, f.db.Exec("UPDATE harness_runs SET status='succeeded'").Error)
	f.now = f.now.Add(2 * time.Minute)
	must(t, a.Cleanup(f.ctx, f.db, 10))
	if len(f.mem.data) != 1 {
		t.Fatal("last reference did not release the old object")
	}
	_, _, err = a.Preview(f.ctx, f.db, f.web, third.FileID)
	must(t, err)
}

func TestConcurrentAttachmentUploads(t *testing.T) {
	f := setup(t)
	body := synthetic(2)
	const copies = 8
	type result struct {
		view a.View
		err  error
	}
	results := make(chan result, copies)
	for range copies {
		go func() {
			v, err := a.Upload(f.ctx, f.db, f.web, body, "image/png")
			results <- result{v, err}
		}()
	}
	ids := make(map[string]bool)
	for range copies {
		r := <-results
		if r.err != nil || ids[r.view.FileID] || r.view.FileID == "" {
			t.Errorf("independent upload failed or repeated a handle: %v", r.err)
		}
		ids[r.view.FileID] = true
	}
	if len(f.mem.data) != 1 {
		t.Fatalf("concurrent uploads wrote %d objects", len(f.mem.data))
	}
	f.now = f.now.Add(24 * time.Hour)
	done := make(chan error, 2)
	for range 2 {
		go func() { done <- a.Cleanup(f.ctx, f.db, copies) }()
	}
	must(t, errors.Join(<-done, <-done))
	if len(f.mem.data) != 0 {
		t.Fatal("simultaneous expiry leaked a shared object")
	}
}

func TestAttachmentContentLookup(t *testing.T) {
	f := setup(t)
	const text = "synthetic document"
	doc, err := a.UploadNamed(f.ctx, f.db, f.web, "before.txt", []byte(text), "text/plain")
	must(t, err)
	// Recreate the previous schema's lack of a digest for document originals.
	var old model.File
	must(t, f.db.Where("file_id=?", doc.FileID).Take(&old).Error)
	envelope := binary.BigEndian.AppendUint32([]byte("FLQDOC\x01"), uint32(len(text)))
	envelope = binary.BigEndian.AppendUint32(envelope, uint32(len(text)))
	envelope = append(envelope, []byte(text+text)...)
	f.mem.data[old.ObjectKey] = envelope
	must(t, f.db.Model(&old).Updates(map[string]any{"kind": "document", "text_bytes": len(text), "sha256": fmt.Sprintf("%x", sha256.Sum256(envelope)), "content_sha256": ""}).Error)
	input := a.UploadCheck{Name: "after.TXT", MimeType: "text/plain", SizeBytes: int64(len(text)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(text)))}
	check := func() *a.View {
		t.Helper()
		v, err := a.CheckUpload(f.ctx, f.db, f.web, input)
		must(t, err)
		return v
	}
	same := check()
	if same == nil || same.FileID == doc.FileID || same.Name != input.Name || len(f.mem.data) != 1 {
		t.Fatal("legacy document was not reused")
	}
	var row model.File
	must(t, f.db.Where("file_id=?", doc.FileID).Take(&row).Error)
	if row.SHA256 == input.SHA256 || row.ContentSHA256 != input.SHA256 || row.Name != "before.txt" {
		t.Fatal("backfill changed envelope checksum, name or raw digest")
	}
	input.Name = "after.csv"
	if check() == nil {
		t.Fatal("identical raw bytes not reused across renamed files")
	}
	input.Name = "after.TXT"
	f.mem.openErr = errors.New("transient read failure")
	if _, err = a.CheckUpload(f.ctx, f.db, f.web, input); !errors.Is(err, a.ErrUnavailable) {
		t.Fatal("outage misreported as a miss", err)
	}
	f.mem.openErr = nil
	f.mem.data[row.ObjectKey][0] ^= 1
	if check() != nil {
		t.Fatal("corrupt envelope reused")
	}
	_, err = a.UploadNamed(f.ctx, f.db, f.web, input.Name, []byte(text), input.MimeType)
	must(t, err)
	if len(f.mem.data) != 2 || check() == nil {
		t.Fatal("could not replace a corrupt object")
	}
	clear(f.mem.data)
	if check() != nil {
		t.Fatal("missing objects reused")
	}
	_, err = a.UploadNamed(f.ctx, f.db, f.web, input.Name, []byte(text), input.MimeType)
	must(t, err)
	if len(f.mem.data) != 1 || check() == nil {
		t.Fatal("failed to recover from missing storage")
	}
}
