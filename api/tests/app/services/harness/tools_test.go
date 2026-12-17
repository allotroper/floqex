package harness_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/models/harnessfile"
	"github.com/allotroper/floqex/api/app/services/harness"
	"github.com/allotroper/floqex/api/app/services/harness/files"
	"github.com/allotroper/floqex/api/library/deepcore/sandbox"
)

// Used sequentially, with an optional interposition before committing a file.
type memoryObjects struct {
	data  map[string][]byte
	onPut func()
}

func (o *memoryObjects) Put(_ context.Context, key string, body []byte) error {
	if _, ok := o.data[key]; ok {
		return files.ErrConflict
	}
	o.data[key] = bytes.Clone(body)
	if o.onPut != nil {
		o.onPut()
	}
	return nil
}
func (o *memoryObjects) Open(_ context.Context, key string) (io.ReadCloser, error) {
	data, ok := o.data[key]
	if !ok {
		return nil, files.ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}
func (o *memoryObjects) Delete(_ context.Context, key string) error { delete(o.data, key); return nil }

type isolatedRunner struct{ calls int }

func (r *isolatedRunner) Run(_ context.Context, req sandbox.Request) (sandbox.Result, error) {
	r.calls++
	if string(req.ArgsJSON) != `{"months":12}` || req.Code != "sample" || req.Timeout != time.Second*30 {
		return sandbox.Result{}, sandbox.ErrInvalidRequest
	}
	return sandbox.Result{ResultJSON: json.RawMessage(`{"total":3600}`)}, nil
}

func pipeline() []harness.Action {
	return []harness.Action{
		{Kind: "file.write", Input: json.RawMessage(`{"path":"input.json","base_version":0,"content":{"months": 12}}`)},
		{Kind: "file.read", Input: json.RawMessage(`{"path":"input.json","version":1}`)},
		{Kind: "sandbox.python", Input: json.RawMessage(`{"code":"sample"}`)},
		{Kind: "file.write", Input: json.RawMessage(`{"path":"result.json","base_version":0}`)},
	}
}

func TestHarnessIsolatedPipeline(t *testing.T) {
	db := database(t)
	obj := &memoryObjects{data: map[string][]byte{}}
	storage := files.New(db, obj)
	s, err := harness.NewRuntime(db, storage)
	if err != nil {
		t.Fatal(err)
	}
	runner := &isolatedRunner{}
	ctx, cancel := context.WithTimeout(sandbox.WithRunner(t.Context(), runner), 4*time.Second)
	defer cancel()
	run, err := harness.SubmitPrivate(ctx, db, owner, "report", pipeline())
	if err != nil {
		t.Fatal(err)
	}
	w := worker(s, "private")
	stopped := make(chan error, 1)
	go func() { stopped <- w.Serve(ctx, false) }()
	defer func() {
		cancel()
		if err := <-stopped; !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	}()
	for {
		r, err := s.Run(ctx, owner, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if r.Status == harness.Succeeded {
			break
		}
		if r.Status != harness.Queued && r.Status != harness.Running {
			t.Fatalf("bad state %v", r)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	// Read via the task's scoped view, independent of the worker lifetime.
	scope := files.Scope{WorkspaceID: owner.WorkspaceID, UserID: owner.UserID, RunID: run.ID}
	f, data, err := storage.Read(t.Context(), scope, "result.json", 1)
	if err != nil || string(data) != `{"total":3600}` || f.Version != 1 {
		t.Fatalf("file was not restored: %v", err)
	}
	scope.UserID = "21"
	if _, _, err = storage.Read(t.Context(), scope, "result.json", 1); !errors.Is(err, files.ErrNotFound) {
		t.Fatal(err)
	}
	count(t, db, &model.Checkpoint{}, 4)
	count(t, db, &harnessfile.Version{}, 2)
}

func TestHarnessFileLeaseLoss(t *testing.T) {
	db := database(t)
	obj := &memoryObjects{data: map[string][]byte{}, onPut: func() { expire(t, db) }}
	s, err := harness.NewRuntime(db, files.New(db, obj))
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Submit(t.Context(), owner, "expired", pipeline()[:1])
	if err != nil {
		t.Fatal(err)
	}
	if _, err = worker(s, "old").Once(t.Context()); !errors.Is(err, harness.ErrLeaseLost) {
		t.Fatal(err)
	}
	count(t, db, &harnessfile.Version{}, 0)
	if len(obj.data) != 0 {
		t.Fatal("uncommitted bytes not cleaned up")
	}
	if _, err = worker(s, "new").Once(t.Context()); !errors.Is(err, files.ErrNotFound) {
		t.Fatal(err)
	}
	if run, err := s.Run(t.Context(), owner, r.ID); err != nil || run.Status != harness.NeedsReconciliation {
		t.Fatal("write uncertainty not preserved", err)
	}
}

func TestHarnessBlocksUnsafeSteps(t *testing.T) {
	db := database(t)
	obj := &memoryObjects{data: map[string][]byte{}}
	s, err := harness.NewRuntime(db, files.New(db, obj))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ kind, input, code string }{
		{"sandbox.python", `{"code":"sample"}`, "sandbox_unavailable"},
		{"sandbox.python", `{"code":"sample","runtime":"local"}`, "invalid_input"},
		{"file.write", `{"path":"file","base_version":0,"run_id":"99","content":1}`, "invalid_input"},
		{"file.write", `{"path":"../other","base_version":0,"content":1}`, "invalid_input"},
	} {
		r, err := s.Submit(t.Context(), owner, tc.input, []harness.Action{{Kind: tc.kind, Input: json.RawMessage(tc.input)}})
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := worker(s, "worker").Once(t.Context()); !ok || err == nil {
			t.Fatal("expected refusal")
		}
		r, err = s.Run(t.Context(), owner, r.ID)
		if err != nil || r.Status != harness.Failed || r.ErrorCode != tc.code {
			t.Fatalf("expected %s: %v %v", tc.code, r, err)
		}
	}
	if len(obj.data) > 0 {
		t.Fatal("out of scope write")
	}
}
