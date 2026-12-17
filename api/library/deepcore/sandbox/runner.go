// Package sandbox executes a single Python main(args) in a disposable sandbox.
// Only the dedicated execution service may instantiate a local runner. Neither
// the application nor the worker needs access to a container engine.
package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrUnavailable    = errors.New("isolated sandbox unavailable")
	ErrInvalidRequest = errors.New("invalid sandbox request")
	ErrExecution      = errors.New("sandbox execution failed")
	ErrOutputLimit    = errors.New("sandbox output limit exceeded")
	ErrCleanup        = errors.New("sandbox cleanup could not be confirmed")
)

const (
	maxCodeBytes   = 256 << 10
	maxArgsBytes   = 1 << 20
	maxOutputBytes = 1 << 20
)

type Runner interface {
	Run(context.Context, Request) (Result, error)
}

// Request accepts data only. Executable, image, mounts, environment and
// container name are never selected by the caller.
type Request struct {
	Code     string          `json:"code"`
	ArgsJSON json.RawMessage `json:"args_json,omitempty"`
	Timeout  time.Duration   `json:"timeout"`
}

// Result is untrusted, including the JSON value returned by main.
type Result struct {
	ResultJSON json.RawMessage `json:"result_json"`
	Stdout     string          `json:"stdout"`
	Stderr     string          `json:"stderr"`
}

// Validated applies the same bounds and defaults at both ends of the RPC.
func (q Request) Validated() (Request, error) {
	if len(q.Code) > maxCodeBytes || !utf8.ValidString(q.Code) || strings.TrimSpace(q.Code) == "" ||
		strings.ContainsRune(q.Code, 0) || len(q.ArgsJSON) > maxArgsBytes ||
		q.Timeout < 0 || q.Timeout > 300*time.Second {
		return Request{}, ErrInvalidRequest
	}
	if q.Timeout == 0 {
		q.Timeout = 30 * time.Second
	}
	if q.ArgsJSON == nil {
		q.ArgsJSON = json.RawMessage("{}")
	}
	args := bytes.TrimSpace(q.ArgsJSON)
	if len(args) == 0 || args[0] != '{' || !utf8.Valid(args) || !json.Valid(args) {
		return Request{}, ErrInvalidRequest
	}
	return q, nil
}

// This constant is the only Python program on the command line. Neither code
// nor arguments are exposed via container configuration, command line or env.
const pythonMain = `
import asyncio, contextlib, inspect, io, json, sys
from typing import Any, Dict

class Capture(io.StringIO):
    def write(self, text):
        if self.tell() + len(text) > 1048576:
            raise OverflowError()
        return super().write(text)

q = json.loads(sys.stdin.readline())
scope = {"Args": Dict[str, Any], "Output": Dict[str, Any], "asyncio": asyncio, "inspect": inspect}
out, err = Capture(), Capture()
with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
    exec(q["code"], scope, scope)
    result = scope["main"](q["args_json"])
    if inspect.isawaitable(result):
        result = asyncio.run(result)
json.dump({"result_json": result, "stdout": out.getvalue(), "stderr": err.getvalue()},
          sys.stdout, ensure_ascii=False, allow_nan=False)
`
