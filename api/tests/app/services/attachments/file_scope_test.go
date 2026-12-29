package attachments_test

import (
	"bytes"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/allotroper/floqex/api/app/models/harness"
	a "github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/filepolicy"
	"gorm.io/gorm"
)

func TestFileAccessRetainsMixedAttachmentOrdinals(t *testing.T) {
	f := setup(t)
	t.Setenv("APPENV_CHAT_IMAGES_WORKSPACES", "")
	settings, err := filepolicy.System(f.db)
	must(t, err)
	settings.FileLimits.MaxFiles = 6
	settings, err = filepolicy.SaveSystem(f.db, settings)
	must(t, err)
	var inputs a.Inputs
	for i := 1; i <= 5; i++ {
		name := fmt.Sprintf("file-%d.txt", i)
		view, err := a.UploadNamed(f.ctx, f.db, f.web, name, []byte(name), "text/plain")
		must(t, err)
		inputs = append(inputs, a.Input{Type: view.Type, FileID: view.FileID})
	}
	inputs = append(inputs, f.upload(t, f.web, 1))
	run := f.agent(t, 194, "running")
	const task = "workflow:mixed-attachments"
	must(t, f.db.Transaction(func(tx *gorm.DB) error {
		if err := a.Bind(tx, run, inputs); err != nil {
			return err
		}
		if err := a.GrantFiles(tx, run, task); err != nil {
			return err
		}
		if err := a.Grant(tx, run, task); err != nil {
			return err
		}
		return a.LinkMessage(tx, run, run.ID)
	}))
	// An administrator can lower intake limits without breaking accepted work.
	settings.FileLimits.MaxFiles = 2
	_, err = filepolicy.SaveSystem(f.db, settings)
	must(t, err)
	files := &a.FileAccess{DB: f.db, Run: run, TaskID: task, Current: true}
	selected, err := files.SelectedTextWithOrdinals(f.ctx)
	must(t, err)
	if len(selected) != 5 || selected[4].Ordinal != 5 || selected[4].Text != "file-5.txt" {
		t.Fatalf("unexpected file selection: %v", selected)
	}
	images := a.NewImageAccess(f.db, run, task)
	refs, err := images.List(f.ctx, 6)
	must(t, err)
	loaded, err := images.Load(f.ctx, refs)
	must(t, err)
	if len(loaded) != 1 || loaded[0].Ordinal != 6 || !bytes.Equal(loaded[0].Data, synthetic(1)) {
		t.Fatal("image lost its original mixed attachment ordinal")
	}
	must(t, f.db.Model(&harness.Run{}).Where("id=?", run.ID).Update("status", "succeeded").Error)
	next := f.agent(t, 197, "running")
	history, err := a.History(f.db, next, "", 1)
	must(t, err)
	if len(history) != 1 || history[0].Ordinal != 6 {
		t.Fatalf("unexpected history image: %v", history)
	}
	must(t, a.SelectHistory(f.db, next, task, []string{history[0].ID}, false))
	loaded, err = a.Images(f.ctx, f.db, next, task, false)
	must(t, err)
	if len(loaded) != 1 || loaded[0].Ordinal != 6 {
		t.Fatal("history retrieval lost the accepted mixed attachment ordinal")
	}
}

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
