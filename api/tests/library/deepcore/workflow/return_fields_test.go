package workflow_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/library/deepcore/sandbox"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
)

type returnRunner struct {
	value  string
	fail   bool
	cancel context.CancelFunc
}

func (r returnRunner) Run(ctx context.Context, _ sandbox.Request) (sandbox.Result, error) {
	if r.cancel != nil {
		r.cancel()
		<-ctx.Done()
		return sandbox.Result{}, ctx.Err()
	}
	if r.fail {
		return sandbox.Result{}, sandbox.ErrExecution
	}
	return sandbox.Result{ResultJSON: json.RawMessage(r.value)}, nil
}

func TestWorkflowReturnFields(t *testing.T) {
	const graph = `{"nodes":[
		{"slug":"code","id":"12345678","code":"def main(args): return {}","outputs":{"data":[
			{"name":"passed","type":"bool","value":true},{"name":"details","type":"object"}
		]}},
		{"slug":"output_message","id":"87654321","inputs":{"data":[{"name":"output","value":"approved?"}]},"return_fields":[
			{"name":"passed","type":"bool","source":"node","node_id":"12345678","field":"passed"},
			{"name":"details","type":"object","source":"node","node_id":"12345678","field":"details"},
			{"name":"answer","type":"string","source":"constant","value":""},
			{"name":"zero","type":"int","source":"constant","value":0}
		]}
	]}`
	parse := func(raw string) workflow.Graph {
		var g workflow.Graph
		if err := json.Unmarshal([]byte(raw), &g); err != nil {
			t.Fatal(err)
		}
		return g
	}
	g := parse(graph)
	if err := g.ValidateReturnFields(); err != nil {
		t.Fatal(err)
	}
	const valid = `{"passed":false,"details":{"items":[false,0,null]}}`
	ctx := sandbox.WithRunner(t.Context(), returnRunner{value: valid})
	for _, debug := range []bool{false, true} {
		g = parse(graph)
		stream := make(chan any, 20)
		r := workflow.RunGraph(ctx, g, workflow.RunOption{Workers: 2, EmitOutputNodeEvents: debug}, stream)
		want := map[string]any{"passed": false, "details": map[string]any{"items": []any{false, float64(0), nil}}, "answer": "", "zero": int64(0)}
		if r.Err != nil || !reflect.DeepEqual(r.Fields, want) || workflow.AssistantOutputText(g, r) != "approved?" {
			t.Fatalf("typed outputs: %#v", r)
		}
		finished := false
		for raw := range stream {
			event := raw.(map[string]any)
			if event["event"] != "workflow_finished" {
				continue
			}
			finished = true
			data := event["data"].(map[string]any)
			fields, present := data["outputs"].(map[string]any)["fields"]
			if present != debug || debug && !reflect.DeepEqual(fields, want) {
				t.Fatalf("exposed fields for debug=%v", debug)
			}
		}
		if !finished {
			t.Fatal("missing terminal event")
		}
	}
	for _, bad := range []string{
		strings.Replace(graph, `"zero"`, `"passed"`, 1),
		strings.Replace(graph, `"field":"passed"`, `"field":"missing"`, 1),
		strings.Replace(graph, `"value":0`, `"value":null`, 1),
		strings.Replace(graph, `"value":0`, `"value":"0"`, 1),
		strings.Replace(graph, `"node_id":"12345678"`, `"node_id":"87654321"`, 1),
	} {
		if parse(bad).ValidateReturnFields() == nil {
			t.Fatalf("accepted invalid graph %s", bad)
		}
	}
	for _, runner := range []returnRunner{
		{value: `{"details":{}}`}, // persisted examples cannot substitute for a missing pass/fail result
		{value: `{"passed":null,"details":{}}`},
		{value: `{"details":{"passed":true}}`}, // Legacy flattened aliases cannot fill a review field.
		{value: `{"passed":"true","details":{}}`},
		{value: valid, fail: true},
	} {
		g = parse(graph)
		r := workflow.RunGraph(sandbox.WithRunner(t.Context(), runner), g, workflow.RunOption{CancelOnFirstError: true}, nil)
		if r.Err == nil || r.Fields != nil || workflow.AssistantOutputText(g, r) != "" {
			t.Fatalf("partial success: %+v", r)
		}
	}
	work, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	g = parse(graph)
	r := workflow.RunGraph(sandbox.WithRunner(work, returnRunner{cancel: cancel}), g, workflow.RunOption{}, nil)
	if !errors.Is(r.Err, context.Canceled) || r.Fields != nil || workflow.AssistantOutputText(g, r) != "" {
		t.Fatalf("canceled execution leaked %+v", r)
	}
}
