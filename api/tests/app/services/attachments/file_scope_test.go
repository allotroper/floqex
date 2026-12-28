package attachments_test

import (
	"bytes"
	"errors"
	"sync"
	"testing"

	a "github.com/allotroper/floqex/api/app/services/attachments"
	"gorm.io/gorm"
)

func TestFileAccessRestriction(t *testing.T) {
	f := setup(t)
	var inputs a.Inputs
	for _, file := range []struct{ name, text string }{{"first.txt", "first body"}, {"second.txt", "second body"}} {
		view, err := a.UploadNamed(f.ctx, f.db, f.web, file.name, []byte(file.text), "text/plain")
		must(t, err)
		inputs = append(inputs, a.Input{Type: view.Type, FileID: view.FileID})
	}
	run := f.agent(t, 195, "running")
	const task = "file-reader-task"
	must(t, f.db.Transaction(func(tx *gorm.DB) error {
		if err := a.Bind(tx, run, inputs); err != nil {
			return err
		}
		return a.GrantFiles(tx, run, task)
	}))
	parent := &a.FileAccess{DB: f.db, Run: run, TaskID: task, Current: true}
	full, err := parent.List(f.ctx, "")
	must(t, err)
	if len(full) != 2 || full[0].Name != "first.txt" || full[1].Name != "second.txt" {
		t.Fatalf("unexpected initial file manifest: %v", full)
	}
	picked := []string{full[1].ID}
	child := parent.Restrict(picked)
	picked[0] = full[0].ID
	if parent.Restrict(nil) != nil || child.Restrict([]string{full[0].ID}) != nil {
		t.Fatal("empty or unrelated selection must not expand the capability")
	}
	narrowed := child.Restrict([]string{full[0].ID, full[1].ID})
	var group sync.WaitGroup
	for _, access := range []*a.FileAccess{child, narrowed, child, narrowed} {
		group.Go(func() {
			rows, err := access.List(f.ctx, "")
			if err != nil || len(rows) != 1 || rows[0].ID != full[1].ID {
				t.Errorf("restricted list widened or changed: %v, %v", rows, err)
				return
			}
			result, err := access.Read(f.ctx, a.FileQuery{ID: full[1].ID, Operation: "read"})
			if err != nil || result.Text != "second body" {
				t.Errorf("selected file unavailable: %v", err)
			}
			if _, err := access.Read(f.ctx, a.FileQuery{ID: full[0].ID, Operation: "read"}); !errors.Is(err, a.ErrDenied) {
				t.Errorf("unselected file read was permitted: %v", err)
			}
			if _, _, err := access.OpenOriginal(f.ctx, full[0].ID); !errors.Is(err, a.ErrDenied) {
				t.Errorf("unselected raw file was permitted: %v", err)
			}
		})
	}
	group.Wait()

	rows, err := parent.List(f.ctx, "")
	if err != nil || len(rows) != len(full) {
		t.Fatalf("restrict changed the parent's view: %v, %v", rows, err)
	}
	raw, _, err := parent.OpenOriginal(f.ctx, full[0].ID)
	if err != nil || !bytes.Equal(raw, []byte("first body")) {
		t.Fatalf("parent lost the first file: %v", err)
	}
}
