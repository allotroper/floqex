package workflow_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/library/deepcore/workflow"
)

func TestWorkflowOutputProgress(t *testing.T) {
	setupInference(t, "openai")
	const branch = `{"nodes":[
		{"id":"aabbccdd","slug":"intent_recognition","provider_config":{"provider_id":"1","model_id":"2"},
		 "inputs":{"data":[{"name":"query","value":"intent"}]},
		 "intent_matching":[{"intent":"match","node_id":"target"},{"intent":"other","node_id":"skipped"}]},
		{"id":"target","slug":"output_message","inputs":{"data":[{"name":"output","value":"chosen {{aabbccdd.matched_node_id}}"}]}},
		{"id":"skipped","slug":"output_message","inputs":{"data":[{"name":"output","value":"unexpected {{aabbccdd.matched_node_id}}"}]}}
	],"edges":[{"from_node_id":"aabbccdd","to_node_id":"target"},{"from_node_id":"aabbccdd","to_node_id":"skipped"}]}`
	for _, tc := range []struct {
		name  string
		debug bool
		want  []string
	}{
		{"default", false, []string{"intent", "message", "workflow_finished"}},
		{"debug", true, []string{"intent", "node_started", "message", "node_finished", "workflow_finished"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			graph := loadGraph(t, branch, "42")
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			events := make(chan any, 16)
			res := workflow.RunGraph(ctx, *graph, workflow.RunOption{EmitOutputNodeEvents: tc.debug}, events)
			if res.Err != nil || workflow.AssistantOutputText(*graph, res) != "chosen target" {
				t.Fatalf("unexpected output or run error: %v", res.Err)
			}
			var sequence []string
			for raw := range events {
				e := raw.(map[string]any)
				name := e["event"].(string)
				data, _ := e["data"].(map[string]any)
				switch name {
				case "node_started", "node_finished":
					if data["node_type"] == "intent_recognition" {
						if name == "node_finished" && data["outputs"].(map[string]any)["matched_node_id"] == "target" {
							sequence = append(sequence, "intent")
						}
						continue
					}
					if data["node_type"] != "output_message" || data["node_id"] != "target" {
						t.Fatalf("unexpected node event: %v", data)
					}
					if name == "node_finished" && (data["status"] != "succeeded" || len(data["outputs"].(map[string]any)) != 0) {
						t.Fatal("output progress should report success without duplicating message content")
					}
				case "message":
					if e["output"] != "chosen target" {
						t.Fatalf("unexpected message: %v", e["output"])
					}
				case "workflow_finished":
					if data["status"] != "succeeded" || data["outputs"].(map[string]any)["output"] != "chosen target" {
						t.Fatal("workflow completion lost output")
					}
				default:
					continue
				}
				sequence = append(sequence, name)
			}
			if !slices.Equal(sequence, tc.want) {
				t.Fatalf("events %v, want %v", sequence, tc.want)
			}
		})
	}

	t.Run("canceled", func(t *testing.T) {
		// An upstream model can stream text before the output node actually runs.
		raw := strings.TrimSuffix(fmt.Sprintf(llmGraph, "cancel"), "]}") + `,{"id":"target","slug":"output_message","inputs":{"data":[{"name":"output","value":"{{aabbccdd.answer}}"}]}}]}`
		graph := loadGraph(t, raw, "42")
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		events := make(chan any, 16)
		done := make(chan workflow.RunResult, 1)
		go func() {
			done <- workflow.RunGraph(ctx, *graph, workflow.RunOption{EmitOutputNodeEvents: true}, events)
		}()
		var status, message string
		for raw := range events {
			e := raw.(map[string]any)
			data, _ := e["data"].(map[string]any)
			if data["node_id"] == "target" {
				t.Error("unexpected output progress during partial stream")
			}
			switch e["event"] {
			case "message":
				message += e["output"].(string)
				cancel()
			case "workflow_finished":
				status = data["status"].(string)
			}
		}
		if result := <-done; result.Err != context.Canceled || status != "canceled" || message != "hel" {
			t.Fatalf("partial stream %q, status %q, error %v", message, status, result.Err)
		}
	})
}
