package sandbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/library/deepcore/sandbox"
)

const image = "registry.invalid/floqex/python@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
const spec = `{
	"State":{"Status":"created"},
	"Config":{"User":"65534:65534","Image":"` + image + `"},
	"HostConfig":{
		"Runtime":"runsc","NetworkMode":"none","IpcMode":"none","CgroupnsMode":"private","ReadonlyRootfs":true,
		"CapDrop":["ALL"],"SecurityOpt":["no-new-privileges=true"],"LogConfig":{"Type":"none"},
		"Memory":268435456,"MemorySwap":268435456,"NanoCpus":1000000000,"PidsLimit":32
	},
	"Mounts":[]
}`

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func fixture(t *testing.T, mode, settings string) (sandbox.Config, string) {
	t.Helper()
	dir := t.TempDir()
	for name, value := range map[string]string{"mode": mode, "spec": settings, "docker": read(t, "testdata/docker.sh")} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0700); err != nil {
			t.Fatal(err)
		}
	}
	return sandbox.Config{Enabled: true, DockerPath: filepath.Join(dir, "docker"), Image: image}, dir
}

func runner(t *testing.T, mode, settings string) (sandbox.Runner, string) {
	t.Helper()
	cfg, dir := fixture(t, mode, settings)
	r, err := sandbox.NewRunsc(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return r, dir
}

func TestSandboxConfiguration(t *testing.T) {
	cfg, dir := fixture(t, "ok", spec)
	for _, bad := range []sandbox.Config{
		{}, {DockerPath: cfg.DockerPath, Image: image},
		{Enabled: true, DockerPath: "docker", Image: image},
		{Enabled: true, DockerPath: cfg.DockerPath, Image: "python:latest"},
		{Enabled: true, DockerPath: cfg.DockerPath, Image: "--privileged"},
		{Enabled: true, DockerPath: cfg.DockerPath, Image: image + "0"},
	} {
		if r, err := sandbox.NewRunsc(bad); r != nil || !errors.Is(err, sandbox.ErrUnavailable) {
			t.Errorf("unsafe config accepted: %v", bad)
		}
	}
	r, err := sandbox.NewRunsc(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []sandbox.Request{
		{}, {Code: strings.Repeat("x", (256<<10)+1)}, {Code: "x", ArgsJSON: json.RawMessage("[]")},
		{Code: "x", ArgsJSON: json.RawMessage("{")}, {Code: "x", ArgsJSON: json.RawMessage("null")},
		{Code: "x", Timeout: -1}, {Code: "x", Timeout: 301 * time.Second},
	} {
		if _, err := r.Run(t.Context(), bad); !errors.Is(err, sandbox.ErrInvalidRequest) {
			t.Fatalf("invalid request: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "events")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("invalid input reached Docker")
	}
}

func TestSandboxIsolation(t *testing.T) {
	for _, tc := range []struct{ name, old, replacement string }{
		{"no-runsc", "", ""},
		{"runtime-args", "", ""},
		{"create-failure", "", ""},
		{"create-and-cleanup-failure", "", ""},
		{"wrong-runtime", "runsc", "runc"},
		{"root", "65534:65534", "0"},
		{"network", `"NetworkMode":"none"`, `"NetworkMode":"bridge"`},
		{"privileged", `"ReadonlyRootfs":true`, `"ReadonlyRootfs":true,"Privileged":true`},
		{"mount", `"Mounts":[]`, `"Mounts":[{"Source":"/host"}]`},
		{"image-volume", `"Config":{`, `"Config":{"Volumes":{"/data":{}},`},
		{"no-memory-bound", `"Memory":268435456`, `"Memory":0`},
		{"log-driver", `"Type":"none"`, `"Type":"json-file"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, dir := runner(t, tc.name, strings.Replace(spec, tc.old, tc.replacement, 1))
			_, err := r.Run(t.Context(), sandbox.Request{Code: "placeholder"})
			if !errors.Is(err, sandbox.ErrUnavailable) {
				t.Fatalf("unsafe runtime accepted: %v", err)
			}
			if errors.Is(err, sandbox.ErrCleanup) != (tc.name == "create-and-cleanup-failure") {
				t.Fatalf("incorrect cleanup status: %v", err)
			}
			got := read(t, filepath.Join(dir, "events"))
			want := "info\ncreate\ninspect\nrm\n"
			switch tc.name {
			case "no-runsc", "runtime-args":
				want = "info\n"
			case "create-failure", "create-and-cleanup-failure":
				want = "info\ncreate\nrm\n"
			}
			if got != want {
				t.Fatalf("unexpected lifecycle %q", got)
			}
		})
	}
}

func TestSandboxExecution(t *testing.T) {
	for _, key := range []string{"DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_TLS_VERIFY", "HTTP_PROXY", "APP_SECRET"} {
		t.Setenv(key, "must-not-pass")
	}
	q := sandbox.Request{Code: "script placeholder --flag\nsecond line", ArgsJSON: json.RawMessage(`{"field":"private-argument"}`)}
	r, dir := runner(t, "ok", spec)
	var previous string
	for i := 0; i < 2; i++ {
		got, err := r.Run(t.Context(), q)
		if err != nil || string(got.ResultJSON) != `{"answer":42}` || got.Stdout != "captured" || got.Stderr != "warning" {
			t.Fatalf("incorrect result: %v, %v", got, err)
		}
		name := read(t, filepath.Join(dir, "name"))
		if name == previous {
			t.Fatal("container name reused")
		}
		previous = name
	}
	if got := read(t, filepath.Join(dir, "events")); got != strings.Repeat("info\ncreate\ninspect\nstart\nrm\n", 2) {
		t.Fatalf("unexpected lifecycle %q", got)
	}
	options := read(t, filepath.Join(dir, "options"))
	for _, flag := range []string{image, "--pull=never", "--runtime=runsc", "--network=none", "--read-only", "--cap-drop=ALL",
		"--user=65534:65534", "--security-opt=no-new-privileges=true", "--memory=256m", "--memory-swap=256m", "--cpus=1",
		"--pids-limit=32", "--log-driver=none", "--entrypoint=/usr/bin/timeout", "--signal=KILL", "30s", "/usr/local/bin/python3"} {
		if !strings.Contains(options, "\n"+flag+"\n") {
			t.Errorf("missing %s", flag)
		}
	}
	for _, forbidden := range []string{"script placeholder", "private-argument", "--env", "--volume", "--mount", "docker.sock", "--privileged"} {
		if strings.Contains(options, forbidden) {
			t.Fatalf("unexpected argument %q", forbidden)
		}
	}
	var input sandbox.Request
	frame := read(t, filepath.Join(dir, "input"))
	if strings.Count(frame, "\n") != 1 || !strings.HasSuffix(frame, "\n") {
		t.Fatal("expected a single newline-delimited payload")
	}
	if err := json.Unmarshal([]byte(frame), &input); err != nil ||
		input.Code != q.Code || string(input.ArgsJSON) != string(q.ArgsJSON) {
		t.Fatal("code and JSON arguments must travel via stdin")
	}
	for mode, want := range map[string]error{"error": sandbox.ErrExecution, "incomplete": sandbox.ErrExecution, "cleanup-failure": sandbox.ErrCleanup, "flood": sandbox.ErrOutputLimit} {
		t.Run(mode, func(t *testing.T) {
			r, dir := runner(t, mode, spec)
			got, err := r.Run(t.Context(), q)
			if !errors.Is(err, want) || len(got.ResultJSON) != 0 || strings.Contains(err.Error(), "private") {
				t.Fatalf("invalid result %v, %v", got, err)
			}
			if !strings.HasSuffix(read(t, filepath.Join(dir, "events")), "start\nrm\n") {
				t.Fatal("cleanup missing")
			}
		})
	}
}

func TestSandboxCancellation(t *testing.T) {
	r, dir := runner(t, "wait", spec)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := r.Run(ctx, sandbox.Request{Code: "placeholder"})
		done <- err
	}()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(dir, "input")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("did not reach start: %v", <-done)
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	if got := read(t, filepath.Join(dir, "events")); !strings.HasSuffix(got, "start\nrm\n") {
		t.Fatalf("cancel leaked container: %q", got)
	}

	r, dir = runner(t, "wait", spec)
	if _, err := r.Run(t.Context(), sandbox.Request{Code: "placeholder", Timeout: time.Second}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout lost: %v", err)
	}
	if got := read(t, filepath.Join(dir, "events")); !strings.HasSuffix(got, "start\nrm\n") {
		t.Fatalf("timeout leaked container: %q", got)
	}
}
