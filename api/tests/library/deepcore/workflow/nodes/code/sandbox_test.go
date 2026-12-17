package code_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/services/plaza"
	"github.com/allotroper/floqex/api/library/deepcore/sandbox"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/code"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
)

type runnerFunc func(context.Context, sandbox.Request) (sandbox.Result, error)

func (fn runnerFunc) Run(ctx context.Context, req sandbox.Request) (sandbox.Result, error) {
	return fn(ctx, req)
}

func TestWorkflowCodeSandbox(t *testing.T) {
	const debug = `{"nodes":[
		{"id":"aabbccdd","slug":"code","language":"Py","code":"def main(args): return args","timeout_seconds":7,
		 "runner":"local","image":"other","docker_path":"/ignored",
		 "inputs":{"data":[{"name":"query","value":"input"},{"name":"runner","value":"local"},{"name":"params","value":"old"}]}},
		{"id":"out","slug":"output_message","inputs":{"data":[{"name":"output","value":"{{aabbccdd.answer}}"}]}}
	],"edges":[{"from_node_id":"aabbccdd","to_node_id":"out"}]}`
	const legacy = `{"workflow":{"graph":{"nodes":[
		{"id":"aabbccdd","slug":"code","inputs":{"data":[{"name":"code","value":"def main(args): return args"},
		 {"name":"language","value":"python"},{"name":"timeout_seconds","value":"900"},
		 {"name":"query","value":"input"},{"name":"runner","value":"local"},{"name":"params","value":"old"}]}},
		{"id":"out","slug":"output_message","inputs":{"data":[{"name":"output","value":"{{aabbccdd.answer}}"}]}}
	],"edges":[{"from_node_id":"aabbccdd","to_node_id":"out"}]}}}`
	for _, tc := range []struct {
		name    string
		timeout time.Duration
	}{
		{"debug", 7 * time.Second},
		{"legacy", 300 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var graph *workflow.Graph
			var err error
			if tc.name == "debug" {
				var draft workflow.Graph
				if err := json.Unmarshal([]byte(debug), &draft); err != nil {
					t.Fatal(err)
				}
				draft.StripForPersistence()
				graph, err = draft.Clone()
			} else {
				snapshot := json.RawMessage(legacy)
				graph, err = plaza.LoadWorkflowGraphFromRelease(core_app_release.CoreAppRelease{OverrideConfigs: &snapshot})
			}
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			ctx := sandbox.WithRunner(t.Context(), runnerFunc(func(ctx context.Context, req sandbox.Request) (sandbox.Result, error) {
				calls++
				var args map[string]map[string]any
				if json.Unmarshal(req.ArgsJSON, &args) != nil || len(args) != 1 || args["params"]["query"] != "input" ||
					args["params"]["runner"] != "local" || args["params"]["params"] != nil {
					t.Error("runtime inputs must remain data inside args.params")
				}
				if req.Timeout != tc.timeout || req.Code != "def main(args): return args" {
					t.Error("incorrect code or execution timeout")
				}
				return sandbox.Result{ResultJSON: json.RawMessage(`{"nested":{"answer":"ok"}}`), Stderr: "  warning\n"}, nil
			}))
			events := make(chan any, 16)
			res := workflow.RunGraph(ctx, *graph, workflow.RunOption{CancelOnFirstError: true, EmitOutputNodeEvents: tc.name == "debug"}, events)
			if res.Err != nil || calls != 1 || workflow.AssistantOutputText(*graph, res) != "ok" {
				t.Fatalf("unexpected graph result, calls %d, error %v", calls, res.Err)
			}
			outputs := res.ByNode["aabbccdd"].Outputs
			if v, ok := utils.GetOutputValue(utils.FindOutput(outputs, "stderr")); !ok || v != "warning" || utils.FindOutput(outputs, "nested") == nil {
				t.Fatal("node output contract changed")
			}
		})
	}

	t.Run("unconfigured", func(t *testing.T) {
		var graph workflow.Graph
		if err := json.Unmarshal([]byte(debug), &graph); err != nil {
			t.Fatal(err)
		}
		result := workflow.RunGraph(t.Context(), graph, workflow.RunOption{CancelOnFirstError: true}, make(chan any, 16))
		if result.Err == nil || !strings.Contains(result.ByNode["aabbccdd"].Error, "隔离沙箱未配置") || result.ByNode["out"].Status == base.RunStatusSuccess {
			t.Fatal("unconfigured sandbox must fail before output")
		}
	})

	t.Run("unsupported", func(t *testing.T) {
		ctx := sandbox.WithRunner(t.Context(), runnerFunc(func(context.Context, sandbox.Request) (sandbox.Result, error) {
			t.Error("unsupported language reached runner")
			return sandbox.Result{}, nil
		}))
		n := code.Create()
		n.Language = "javascript"
		check := func(n base.WorkflowNode) {
			t.Helper()
			result := n.Run(ctx).Final()
			if result.Status != base.RunStatusFailed || result.ErrorField != "language" {
				t.Fatalf("unexpected language status %s, field %q", result.Status, result.ErrorField)
			}
		}
		check(n)
		snapshot := json.RawMessage(strings.Replace(legacy, `"python"`, `"js"`, 1))
		graph, err := plaza.LoadWorkflowGraphFromRelease(core_app_release.CoreAppRelease{OverrideConfigs: &snapshot})
		if err != nil {
			t.Fatal(err)
		}
		check(graph.Nodes[0])
	})

	t.Run("canceled", func(t *testing.T) {
		started := make(chan struct{})
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		ctx = sandbox.WithRunner(ctx, runnerFunc(func(ctx context.Context, req sandbox.Request) (sandbox.Result, error) {
			close(started)
			<-ctx.Done()
			return sandbox.Result{ResultJSON: json.RawMessage(`{"answer":"late"}`)}, nil
		}))
		run := code.Create().Run(ctx)
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("runner did not start")
		}
		run.Cancel()
		result := run.Final()
		if result.Status != base.RunStatusFailed || result.Error != context.Canceled.Error() || utils.FindOutput(result.Outputs, "answer") != nil {
			t.Fatal("late result accepted after cancellation")
		}
	})

	for _, tc := range []struct {
		name, field, message string
		err                  error
	}{
		{"failure", "", "执行失败", errors.New("sensitive transport details")},
		{"timeout", "timeout_seconds", "超时", context.DeadlineExceeded},
		{"cleanup", "", "清理", errors.Join(context.DeadlineExceeded, sandbox.ErrCleanup)},
		{"malformed", "", "JSON", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := sandbox.WithRunner(t.Context(), runnerFunc(func(context.Context, sandbox.Request) (sandbox.Result, error) {
				return sandbox.Result{Stderr: "sensitive diagnostic", ResultJSON: json.RawMessage("{")}, tc.err
			}))
			result := code.Create().Run(ctx).Final()
			if result.Status != base.RunStatusFailed || result.ErrorField != tc.field || !strings.Contains(result.Error, tc.message) ||
				strings.Contains(result.Error, "sensitive") || utils.FindOutput(result.Outputs, "stderr") != nil {
				t.Fatal("incorrect sandbox failure or leaked diagnostic")
			}
		})
	}
}
