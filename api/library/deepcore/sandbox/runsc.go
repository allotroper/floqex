package sandbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Config is local operator configuration on a dedicated, trusted Linux
// execution node. The administrator controls the CLI, daemon, runsc binary
// and pinned image (with GNU timeout and Python 3). No image is pulled.
type Config struct {
	Enabled    bool
	DockerPath string
	Image      string
}

type runsc struct{ config Config }

var pinned = regexp.MustCompile(`^([a-z0-9.-]+:[0-9]+/)?[a-z0-9][a-z0-9._/-]*@sha256:[a-f0-9]{64}$`)

func NewRunsc(cfg Config) (Runner, error) {
	if !cfg.Enabled || !filepath.IsAbs(cfg.DockerPath) || filepath.Clean(cfg.DockerPath) != cfg.DockerPath ||
		len(cfg.Image) > 512 || !pinned.MatchString(cfg.Image) {
		return nil, ErrUnavailable
	}
	info, err := os.Lstat(cfg.DockerPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 || info.Mode().Perm()&0022 != 0 {
		return nil, ErrUnavailable
	}
	return &runsc{config: cfg}, nil
}

func (r *runsc) Run(ctx context.Context, req Request) (result Result, err error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	req, err = req.Validated()
	if err != nil {
		return Result{}, err
	}
	input, err := json.Marshal(req)
	if err != nil {
		return Result{}, ErrInvalidRequest
	}
	ctx, cancel := context.WithTimeout(ctx, req.Timeout)
	defer cancel()

	// Don't load the service account's Docker contexts, proxy env injection
	// or credential helpers. Never mount this directory in the container.
	configDir, err := os.MkdirTemp("", "floqex-sandbox-cli-")
	if err != nil {
		return Result{}, ErrUnavailable
	}
	defer os.RemoveAll(configDir)
	cli := dockerCLI{path: r.config.DockerPath, dir: configDir}
	// Require stock runsc options. A daemon-level runtimeArgs override can
	// change host access independently of per-container Docker flags.
	info, err := cli.call(ctx, nil, "info", "--format",
		`{{.OSType}} {{with index .Runtimes "runsc"}}{{.Path}} {{len .Args}}{{end}}`)
	if err != nil {
		return Result{}, err
	}
	fields := strings.Fields(string(info))
	if len(fields) != 3 || fields[0] != "linux" || filepath.Base(fields[1]) != "runsc" || fields[2] != "0" {
		return Result{}, ErrUnavailable
	}

	// Also enforce a wall-clock limit inside the container if the execution
	// service dies. The timeout process is PID 1. No application data is
	// sent until inspection of the newly created container succeeds.
	name := "floqex-sandbox-" + strings.ToLower(rand.Text())
	deadline, _ := ctx.Deadline()
	seconds := max(1, int((time.Until(deadline)+time.Second-1)/time.Second))
	_, err = cli.call(ctx, nil, "create", "--name="+name,
		"--interactive", "--pull=never", "--runtime=runsc", "--restart=no",
		"--network=none", "--ipc=none", "--cgroupns=private", "--init=false",
		"--read-only", "--user=65534:65534",
		"--cap-drop=ALL", "--security-opt=no-new-privileges=true",
		"--memory=256m", "--memory-swap=256m", "--cpus=1", "--pids-limit=32",
		"--ulimit=nofile=128:128", "--ulimit=core=0:0", "--no-healthcheck",
		"--log-driver=none", "--entrypoint=/usr/bin/timeout", r.config.Image,
		"--signal=KILL", strconv.Itoa(seconds)+"s", "/usr/local/bin/python3",
		"-I", "-B", "-S", "-c", pythonMain)
	// Even a canceled create can leave a container on the daemon. The
	// cryptographically random name allows removal without a returned ID.
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, e := cli.call(cleanup, nil, "rm", "--force", "--volumes", name); e != nil {
			result, err = Result{}, errors.Join(err, ErrCleanup)
		}
	}()
	if err != nil {
		return Result{}, err
	}
	spec, err := cli.call(ctx, nil, "inspect", "--type=container", "--format={{json .}}", name)
	if err != nil {
		return Result{}, err
	}
	if !isolated(spec, r.config.Image) {
		return Result{}, ErrUnavailable
	}
	// Frame one compact JSON record. An interactive attach may keep stdin
	// open after the last byte, so the script must not wait for EOF.
	data, err := cli.call(ctx, append(input, '\n'), "start", "--attach", "--interactive", name)
	if err != nil {
		return Result{}, err
	}
	if json.Unmarshal(data, &result) != nil || len(result.ResultJSON) == 0 {
		return Result{}, ErrExecution
	}
	return result, nil
}

// Reject weakened daemon settings and implicit image volumes before start.
func isolated(spec []byte, image string) bool {
	var c struct {
		State  struct{ Status string }
		Config struct {
			User, Image string
			Volumes     map[string]json.RawMessage
		}
		HostConfig struct {
			Runtime, NetworkMode, IpcMode, PidMode, CgroupnsMode string
			Privileged, ReadonlyRootfs                           bool
			CapDrop, CapAdd, SecurityOpt, Binds, GroupAdd        []string
			Devices, DeviceRequests                              []json.RawMessage
			Memory, MemorySwap, NanoCpus, PidsLimit              int64
			LogConfig                                            struct{ Type string }
		}
		Mounts []json.RawMessage
	}
	if json.Unmarshal(spec, &c) != nil {
		return false
	}
	h := c.HostConfig
	return c.State.Status == "created" && c.Config.Image == image && c.Config.User == "65534:65534" &&
		h.Runtime == "runsc" && h.NetworkMode == "none" && h.IpcMode == "none" &&
		h.CgroupnsMode == "private" && len(h.GroupAdd) == 0 &&
		(h.PidMode == "" || h.PidMode == "private") && !h.Privileged && h.ReadonlyRootfs &&
		len(c.Mounts)+len(c.Config.Volumes)+len(h.Binds)+len(h.Devices)+len(h.DeviceRequests)+len(h.CapAdd) == 0 &&
		len(h.CapDrop) == 1 && h.CapDrop[0] == "ALL" &&
		len(h.SecurityOpt) == 1 && (h.SecurityOpt[0] == "no-new-privileges" || h.SecurityOpt[0] == "no-new-privileges=true") &&
		h.LogConfig.Type == "none" && h.Memory == 256<<20 && h.MemorySwap == h.Memory &&
		h.NanoCpus == 1e9 && h.PidsLimit == 32
}

type dockerCLI struct{ path, dir string }

func (d dockerCLI) call(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	cmd := exec.CommandContext(ctx, d.path, append([]string{"--host=unix:///var/run/docker.sock"}, args...)...)
	cmd.Dir = d.dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + d.dir, "DOCKER_CONFIG=" + d.dir}
	cmd.WaitDelay = time.Second
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	var stdout bytes.Buffer
	var total atomic.Int64
	cmd.Stdout = limitedOutput{&stdout, &total, cancel}
	cmd.Stderr = limitedOutput{io.Discard, &total, cancel}
	err := cmd.Run()
	if cause := context.Cause(ctx); cause != nil {
		return nil, cause
	}
	// Docker diagnostics and raw tracebacks may contain secrets.
	if err != nil {
		if input != nil {
			return nil, ErrExecution
		}
		return nil, ErrUnavailable
	}
	return stdout.Bytes(), nil
}

type limitedOutput struct {
	dst    io.Writer
	total  *atomic.Int64
	cancel context.CancelCauseFunc
}

func (w limitedOutput) Write(p []byte) (int, error) {
	if w.total.Add(int64(len(p))) > maxOutputBytes {
		w.cancel(ErrOutputLimit)
		return 0, ErrOutputLimit
	}
	return w.dst.Write(p)
}
