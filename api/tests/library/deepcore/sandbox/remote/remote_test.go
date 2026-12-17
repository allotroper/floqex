package remote_test

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/library/deepcore/sandbox"
	"github.com/allotroper/floqex/api/library/deepcore/sandbox/remote"
)

func TestSandboxRemoteMTLS(t *testing.T) {
	var calls atomic.Int32
	f := start(t, func(ctx context.Context, q sandbox.Request) (sandbox.Result, error) {
		calls.Add(1)
		if q.Code != "test only" || string(q.ArgsJSON) != "{}" || q.Timeout != 30*time.Second {
			t.Errorf("incorrect wire request: %+v", q)
		}
		return sandbox.Result{ResultJSON: json.RawMessage(`{"ok":true}`), Stdout: "summary"}, nil
	}, nil)
	q := sandbox.Request{Code: "test only"}
	got, err := f.client(t).Run(t.Context(), q)
	if err != nil || string(got.ResultJSON) != `{"ok":true}` || got.Stdout != "summary" {
		t.Fatalf("mTLS round trip: %+v, %v", got, err)
	}
	for _, bad := range []string{"http://localhost", f.url + "/other", f.url + "?token=private", f.url + "#anchor", "https://user@example.invalid"} {
		if _, err := remote.NewClient(bad, f.serviceCA.caFile, f.worker.cert, f.worker.key); err != sandbox.ErrUnavailable {
			t.Errorf("unexpected endpoint acceptance: %v", err)
		}
	}
	for _, bad := range []pair{f.workerCA.issue(t, workerURI+"-other"), newIssuer(t).issue(t, workerURI)} {
		c := f
		c.worker = bad
		if _, err := c.client(t).Run(t.Context(), q); err != sandbox.ErrUnavailable {
			t.Fatalf("invalid worker was accepted: %v", err)
		}
	}
	bad := f
	bad.serviceCA = newIssuer(t)
	if _, err := bad.client(t).Run(t.Context(), q); err != sandbox.ErrUnavailable {
		t.Fatalf("invalid service was trusted: %v", err)
	}
	for _, c := range []*http.Client{f.raw(t, tls.VersionTLS13, false), f.raw(t, tls.VersionTLS12, true)} {
		resp, err := c.Post(f.url+"/v1/python", "application/json", strings.NewReader(`{"code":"test only"}`))
		if err == nil {
			resp.Body.Close()
			t.Fatalf("expected TLS handshake failure, got %d", resp.StatusCode)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("invalid caller reached runner %d times", calls.Load()-1)
	}
}

func TestSandboxRemoteLimits(t *testing.T) {
	var calls atomic.Int32
	f := start(t, func(ctx context.Context, q sandbox.Request) (sandbox.Result, error) {
		calls.Add(1)
		return sandbox.Result{}, sandbox.ErrExecution
	}, nil)
	c := f.raw(t, tls.VersionTLS13, true)
	for _, tc := range []struct {
		typ, body string
		status    int
	}{
		{"text/plain", "{}", 415},
		{"application/json", `{"code":"test","image":"other"}`, 400},
		{"application/json", `{"code":"test","timeout":-1}`, 400},
		{"application/json", `{"code":"test","args_json":[]}`, 400},
		{"application/json", `{"code":"test"}{}`, 400},
		{"application/json", strings.Repeat(" ", (4<<20)+1), 413},
	} {
		resp, err := c.Post(f.url+"/v1/python", tc.typ, strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || len(body) != 0 || resp.StatusCode != tc.status {
			t.Fatalf("unexpected failure response %d (%d bytes), want %d", resp.StatusCode, len(body), tc.status)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("bad wire input reached the runner")
	}

	var requests atomic.Int32
	peer := start(t, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch requests.Add(1) {
		case 1:
			http.Redirect(w, r, "/untrusted", http.StatusTemporaryRedirect)
		case 2:
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, strings.Repeat("x", (2<<20)+1))
		case 3:
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"stderr":"private"}`)
		}
	}))
	cl := peer.client(t)
	for i, want := range []error{sandbox.ErrUnavailable, sandbox.ErrOutputLimit, sandbox.ErrUnavailable} {
		if _, err := cl.Run(t.Context(), sandbox.Request{Code: "placeholder"}); err != want || requests.Load() != int32(i+1) {
			t.Fatalf("unsafe peer response accepted or redirect followed: %v, requests=%d", err, requests.Load())
		}
	}
}

func TestSandboxRemoteErrors(t *testing.T) {
	var calls atomic.Int32
	errs := []error{sandbox.ErrExecution, sandbox.ErrOutputLimit, context.DeadlineExceeded, sandbox.ErrInvalidRequest,
		errors.New("private diagnostic"), errors.Join(sandbox.ErrExecution, sandbox.ErrCleanup)}
	f := start(t, func(ctx context.Context, q sandbox.Request) (sandbox.Result, error) {
		i := int(calls.Add(1)) - 1
		if i >= len(errs) {
			t.Error("service resumed after failed cleanup")
			return sandbox.Result{}, sandbox.ErrExecution
		}
		return sandbox.Result{Stderr: "private error text"}, errs[i]
	}, nil)
	r := f.client(t)
	for _, want := range []error{sandbox.ErrExecution, sandbox.ErrOutputLimit, context.DeadlineExceeded, sandbox.ErrInvalidRequest,
		sandbox.ErrUnavailable, sandbox.ErrCleanup, sandbox.ErrUnavailable} {
		res, err := r.Run(t.Context(), sandbox.Request{Code: "placeholder"})
		if err != want || res.Stderr != "" {
			t.Fatalf("unexpected failure: %+v, %v (expected %v)", res, err, want)
		}
	}
	if int(calls.Load()) != len(errs) {
		t.Fatal("failed cleanup did not stop new work")
	}
}

func TestSandboxRemoteCancellation(t *testing.T) {
	started := make(chan struct{}, 2)
	ended := make(chan error, 2)
	f := start(t, func(ctx context.Context, q sandbox.Request) (sandbox.Result, error) {
		started <- struct{}{}
		<-ctx.Done()
		ended <- ctx.Err()
		return sandbox.Result{}, ctx.Err()
	}, nil)
	r := f.client(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	q := sandbox.Request{Code: "placeholder", Timeout: 5 * time.Second}
	done := make(chan error, 1)
	go func() { _, err := r.Run(ctx, q); done <- err }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatalf("runner not reached: %v", <-done)
	}
	_, busy := r.Run(t.Context(), q)
	cancel()
	if err := <-done; err != context.Canceled || busy != sandbox.ErrUnavailable {
		t.Fatalf("cancellation=%v busy=%v", err, busy)
	}
	select {
	case err := <-ended:
		if err != context.Canceled {
			t.Fatalf("server cancellation: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("worker cancellation did not reach runner")
	}
	q.Timeout = 50 * time.Millisecond
	if _, err := r.Run(t.Context(), q); err != context.DeadlineExceeded {
		t.Fatalf("server deadline: %v", err)
	}
}
