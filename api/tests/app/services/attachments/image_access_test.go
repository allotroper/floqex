package attachments_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	model "github.com/allotroper/floqex/api/app/models/attachment"
	a "github.com/allotroper/floqex/api/app/services/attachments"
	"gorm.io/gorm"
)

type countedImages struct {
	*memory
	reads []string
}

func (s *countedImages) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	s.reads = append(s.reads, key)
	return s.memory.Open(ctx, key)
}

func TestWorkflowImageAccessIsLazy(t *testing.T) {
	f := setup(t)
	store := &countedImages{memory: f.mem}
	ctx := a.WithResources(f.ctx, a.Resources{Objects: store})
	first, last := f.upload(t, f.web, 1), f.upload(t, f.web, 3)
	doc, err := a.UploadNamed(ctx, f.db, f.web, "notes.txt", []byte("test"), "text/plain")
	must(t, err)
	const task = "workflow:image-reader"
	run := f.agent(t, 196, "running")
	must(t, f.db.Transaction(func(tx *gorm.DB) error {
		in := a.Inputs{first, {Type: doc.Type, FileID: doc.FileID}, last}
		if err := a.Bind(tx, run, in); err != nil {
			return err
		}
		return a.Grant(tx, run, task)
	}))
	var firstRow, lastRow model.File
	must(t, f.db.Where("file_id=?", first.FileID).Take(&firstRow).Error)
	must(t, f.db.Where("file_id=?", last.FileID).Take(&lastRow).Error)
	// An unrelated missing object must not prevent selecting or loading the
	// third attachment in the original mixed order.
	delete(f.mem.data, firstRow.ObjectKey)
	access := a.NewImageAccess(f.db, run, task)
	all, err := access.List(ctx, 0)
	must(t, err)
	if len(all) != 2 || all[0].Ordinal != 1 || all[1].Ordinal != 3 || len(store.reads) != 0 {
		t.Fatalf("list read originals or reordered attachments: %+v, reads=%d", all, len(store.reads))
	}
	found, err := access.List(ctx, 3)
	must(t, err)
	if len(found) != 1 || found[0].MimeType != "image/png" || found[0].Width != 3 || len(store.reads) != 0 {
		t.Fatal("metadata selection did not preserve the original ordinal")
	}
	raw, err := json.Marshal(found)
	must(t, err)
	if strings.Contains(string(raw), last.FileID) || strings.Contains(string(raw), lastRow.ObjectKey) || strings.Contains(string(raw), "ref") {
		t.Fatal("private reference appeared in JSON")
	}
	missing, err := access.List(ctx, 2)
	must(t, err)
	if imgs, err := access.Load(ctx, missing); err != nil || len(imgs) != 0 || len(store.reads) != 0 {
		t.Fatal("empty selection triggered I/O or widened access", err)
	}
	if _, err := a.NewImageAccess(f.db, run, "workflow:other-task").Load(ctx, found); !errors.Is(err, a.ErrDenied) || len(store.reads) != 0 {
		t.Fatal("different task read selected images", err)
	}
	images, err := access.Load(ctx, found)
	must(t, err)
	if len(images) != 1 || images[0].Ordinal != 3 || !bytes.Equal(images[0].Data, synthetic(3)) ||
		!slices.Equal(store.reads, []string{lastRow.ObjectKey}) {
		t.Fatal("load read an unrelated image or changed selected bytes")
	}
	must(t, f.db.Model(&model.Ref{}).Where("run_id=? AND task_id=? AND ordinal=?", run.ID, task, 3).Update("active", false).Error)
	if _, err := access.Load(ctx, found); !errors.Is(err, a.ErrDenied) || len(store.reads) != 1 {
		t.Fatal("load did not recheck a revoked reference", err)
	}
}
