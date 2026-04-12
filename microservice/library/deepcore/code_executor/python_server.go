package code_executor

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

//go:embed python_worker.py
var pythonWorkerScript string

type executeRequest struct {
	Code     string `json:"code"`
	ArgsJSON string `json:"args_json"`
}

type executeResponse struct {
	ResultJSON string `json:"result_json"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	Error      string `json:"error"`
}

type PythonServer struct {
	mu         sync.Mutex
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	stdout     *bufio.Reader
	scriptPath string
}

var (
	pythonServerOnce sync.Once
	pythonServerInst *PythonServer
)

func GetPythonServer() *PythonServer {
	pythonServerOnce.Do(func() {
		pythonServerInst = &PythonServer{}
	})
	return pythonServerInst
}

func (s *PythonServer) Execute(ctx context.Context, code, argsJSON string) (executeResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if strings.TrimSpace(code) == "" {
		return executeResponse{}, errors.New("code is empty")
	}

	if err := s.ensureStarted(); err != nil {
		return executeResponse{}, err
	}

	req := executeRequest{
		Code:     code,
		ArgsJSON: argsJSON,
	}
	line, err := json.Marshal(req)
	if err != nil {
		return executeResponse{}, err
	}

	if _, err = s.stdin.Write(append(line, '\n')); err != nil {
		s.stopLocked()
		return executeResponse{}, err
	}

	readCh := make(chan struct {
		line string
		err  error
	}, 1)
	go func() {
		l, e := s.stdout.ReadString('\n')
		readCh <- struct {
			line string
			err  error
		}{line: l, err: e}
	}()

	select {
	case <-ctx.Done():
		s.stopLocked()
		return executeResponse{}, ctx.Err()
	case got := <-readCh:
		if got.err != nil {
			s.stopLocked()
			return executeResponse{}, got.err
		}
		var resp executeResponse
		if err = json.Unmarshal([]byte(strings.TrimSpace(got.line)), &resp); err != nil {
			s.stopLocked()
			return executeResponse{}, err
		}
		return resp, nil
	}
}

func (s *PythonServer) ensureStarted() error {
	if s.cmd != nil && s.cmd.Process != nil {
		return nil
	}

	if strings.TrimSpace(s.scriptPath) == "" {
		dir, err := os.MkdirTemp("", "floqex-python-worker-*")
		if err != nil {
			return err
		}
		s.scriptPath = filepath.Join(dir, "python_worker.py")
		if err = os.WriteFile(s.scriptPath, []byte(pythonWorkerScript), 0o600); err != nil {
			return err
		}
	}

	runtime := firstAvailableRuntime("python3", "python")
	if runtime == "" {
		return errors.New("python runtime not found (python3/python)")
	}

	cmd := exec.Command(runtime, "-u", s.scriptPath)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return err
	}

	var stderrBuf bytes.Buffer
	go func() {
		_, _ = io.Copy(&stderrBuf, stderrPipe)
	}()

	if err = cmd.Start(); err != nil {
		return err
	}

	// 快速探活：进程秒退视为启动失败。
	if cmd.ProcessState != nil && cmd.ProcessState.Exited() {
		return fmt.Errorf("python worker exited unexpectedly: %s", stderrBuf.String())
	}

	s.cmd = cmd
	s.stdin = stdin
	s.stdout = bufio.NewReader(stdoutPipe)
	return nil
}

func (s *PythonServer) stopLocked() {
	if s.stdin != nil {
		_ = s.stdin.Close()
	}
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
		_, _ = s.cmd.Process.Wait()
	}
	s.cmd = nil
	s.stdin = nil
	s.stdout = nil
}

func firstAvailableRuntime(candidates ...string) string {
	for _, c := range candidates {
		if strings.TrimSpace(c) == "" {
			continue
		}
		if _, err := exec.LookPath(c); err == nil {
			return c
		}
	}
	return ""
}
