package workflow_test

import (
	"context"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/intent_recognition"
)

func TestWorkflowNodeErrorField(t *testing.T) {
	for _, tc := range []struct {
		template, text, slug, field, message string
	}{
		{"full_conversation", "", "memory_read", "inputs.content", "content is required"},
		{"knowledge_qa", "测试问题", "knowledge_base", "database_id", "请在知识库节点选择知识库"},
		{"summary", "", "llm", "user_prompt", "missing user prompt"},
	} {
		t.Run(tc.template, func(t *testing.T) {
			graph, ok := workflow.NewTemplateGraph(tc.template)
			if !ok || len(graph.Edges) == 0 {
				t.Fatal("missing template or start edge")
			}
			startID, failedID := graph.Edges[0].FromNodeId, graph.Edges[0].ToNodeId
			workflow.AssignGraphRunContext(graph, workflow.RunContext{WorkspaceID: "42", AppID: "50", UserID: "51"})
			inputs := workflow.UpsertInput(nil, "text", tc.text)
			workflow.AssignStartNodeInputs(graph, workflow.UpsertInput(inputs, "conversation_id", "71"))
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			events := make(chan any, 16)
			result := workflow.RunGraph(ctx, *graph, workflow.RunOption{CancelOnFirstError: true}, events)
			failed := result.ByNode[failedID]
			if result.Err == nil || failed.Status != base.RunStatusFailed || failed.Error != tc.message || failed.ErrorField != tc.field {
				t.Fatalf("expected %s.%s to fail with %q, got field %q and error %v", tc.slug, tc.field, tc.message, failed.ErrorField, result.Err)
			}

			nodes := map[string]map[string]any{}
			var status string
			for raw := range events {
				event := raw.(map[string]any)
				switch event["event"] {
				case "node_finished":
					data := event["data"].(map[string]any)
					nodes[data["node_id"].(string)] = data
				case "workflow_finished":
					status = event["data"].(map[string]any)["status"].(string)
				}
			}
			if _, present := nodes[startID]["error_field"]; present || nodes[startID]["status"] != "succeeded" {
				t.Fatal("expected a successful start event without error_field")
			}
			node := nodes[failedID]
			if status != "failed" || node["status"] != "failed" || node["node_type"] != tc.slug ||
				node["error"] != failed.Error || node["error_field"] != failed.ErrorField {
				t.Fatalf("expected failure at %s.%s, got status %v, field %v, error %v", tc.slug, tc.field, node["status"], node["error_field"], node["error"])
			}
		})
	}

	t.Run("intent", func(t *testing.T) {
		n := intent_recognition.Create()
		check := func(field string) {
			t.Helper()
			result, _ := runNode(t, n)
			if result.Status != base.RunStatusFailed || result.ErrorField != field {
				t.Fatalf("expected failure at %q, got %q (%s)", field, result.ErrorField, result.Error)
			}
		}
		check("inputs.query")
		n.Inputs = workflow.UpsertInput(n.Inputs, "query", "测试问题")
		check("intent_matching")
		n.IntentMatching = []intent_recognition.IntentMatchingItem{{Intent: "测试"}}
		check("intent_matching.0")
		n.IntentMatching[0].NodeID = "target"
		check("provider_config")
	})
}
