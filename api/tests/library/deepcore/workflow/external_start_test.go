package workflow_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/allotroper/floqex/api/library/deepcore/sandbox"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/code"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/output_message"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/start"
)

type inputRecorder struct{ payload string }

func (r *inputRecorder) Run(_ context.Context, req sandbox.Request) (sandbox.Result, error) {
	r.payload = string(req.ArgsJSON)
	return sandbox.Result{ResultJSON: json.RawMessage(`{"answer":"ok","not-legacy":"secret"}`)}, nil
}

func TestExternalStartPlaceholders(t *testing.T) {
	t.Run("typed", func(t *testing.T) {
		begin, script, out := start.Create(), code.Create(), output_message.Create()
		begin.ID, script.ID, out.ID = "aabbccdd", "11223344", "55667788"
		begin.Inputs = &base.Inputs{Data: []base.Input{
			{Name: "单号", Type: "int", Value: int64(9007199254740993)},
			{Name: "单价", Type: "float", Value: 2.5},
			{Name: "is-valid", Type: "bool", Value: false},
			{Name: "message_list", Type: "array", Value: []any{map[string]any{"role": "user", "content": "{{11223344.answer}}"}}},
			{Name: "附加 信息", Type: "object", Value: map[string]any{"id": json.Number("9223372036854775808")}},
			{Name: "text", Type: "string", Value: "{{11223344.answer}}"},
		}}
		// Only the extended names create the dependency on the start node.
		script.Inputs = &base.Inputs{Data: []base.Input{
			{Name: "id", Type: "int", Value: "{{aabbccdd.单号}}"},
			{Name: "price", Type: "float", Value: "{{aabbccdd.单价}}"},
			{Name: "valid", Type: "bool", Value: "{{aabbccdd.is-valid}}"},
			{Name: "detail", Type: "object", Value: "{{aabbccdd.附加 信息}}"},
			{Name: "mismatch", Type: "array", Value: "{{aabbccdd.is-valid}}"},
			{Name: "mixed", Type: "int", Value: "id={{aabbccdd.单号}}"},
		}}
		out.Inputs = &base.Inputs{Data: []base.Input{
			{Name: "output", Type: "string", Value: "{{11223344.answer}} {{aabbccdd.message_list}} {{aabbccdd.附加 信息}} {{aabbccdd.text}} {{11223344.not-legacy}}[{{aabbccdd.未提供}}]"},
			{Name: "list", Type: "array", Value: "{{aabbccdd.message_list}}"},
		}}
		g := workflow.Graph{Nodes: []base.WorkflowNode{out, script, begin}}
		recorder := &inputRecorder{}
		ctx := sandbox.WithRunner(t.Context(), recorder)
		result := workflow.RunGraph(ctx, g, workflow.RunOption{Workers: 2, LiteralStartInputs: true}, nil)
		if result.Err != nil {
			t.Fatal(result.Err)
		}
		const args = `{"params":{"detail":{"id":9223372036854775808},"id":9007199254740993,"mismatch":"false","mixed":"id=9007199254740993","price":2.5,"valid":false}}`
		if recorder.payload != args {
			t.Errorf("sandbox got %s", recorder.payload)
		}
		if _, ok := out.Inputs.Data[1].Value.([]any); !ok {
			t.Error("array was converted to a string")
		}
		const answer = `ok [{"content":"{{11223344.answer}}","role":"user"}] {"id":9223372036854775808} {{11223344.answer}} {{11223344.not-legacy}}[]`
		if got := workflow.AssistantOutputText(g, result); got != answer {
			t.Errorf("answer %q", got)
		}
	})
	t.Run("legacy", func(t *testing.T) {
		begin, out := start.Create(), output_message.Create()
		begin.ID, out.ID = "aabbccdd", "11223344"
		begin.Inputs = &base.Inputs{Data: []base.Input{
			{Name: "message_list", Type: "array", Value: []any{map[string]any{"role": "user", "content": "hello"}}},
			{Name: "valid", Type: "bool", Value: false},
		}}
		out.Inputs = &base.Inputs{Data: []base.Input{
			{Name: "output", Type: "string", Value: "{{aabbccdd.message_list}} {{aabbccdd.自定义}}"},
			{Name: "valid", Type: "bool", Value: "{{aabbccdd.valid}}"},
		}}
		g := workflow.Graph{Nodes: []base.WorkflowNode{begin, out}}
		result := workflow.RunGraph(t.Context(), g, workflow.RunOption{}, nil)
		if result.Err != nil || workflow.AssistantOutputText(g, result) != "user: hello {{aabbccdd.自定义}}" || out.Inputs.Data[1].Value != "false" {
			t.Fatal("legacy prompt formatting changed", result.Err)
		}
	})
}
