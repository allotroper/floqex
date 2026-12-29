package workflow_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	svc "github.com/allotroper/floqex/api/app/services/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
)

const attachmentGraph = `{"nodes":[
	{"id":"start","slug":"start","attachment_input":true},
	{"id":"reader","slug":"file_read","operation":"list","attachment_source":{"node_id":"start","field":"attachments"}},
	{"id":"aabbccdd","slug":"llm","file_source":{"node_id":"reader","field":"files"},
	 "provider_config":{"provider_id":"1","model_id":"2"},"user_prompt":"question"},
	{"id":"final","slug":"output_message","inputs":{"data":[{"name":"output","value":"{{aabbccdd.answer}}"}]}}
],"edges":[]}`

func mixedAttachmentGraph() string {
	graph := strings.Replace(attachmentGraph, `"operation":"list"`, `"operation":"attachments"`, 1)
	return strings.Replace(graph, `"file_source":{"node_id":"reader","field":"files"}`, `"file_source":{"node_id":"reader","field":"files"},"image_source":{"node_id":"reader","field":"images"}`, 1)
}

func TestWorkflowAttachmentSources(t *testing.T) {
	f := setupSkillWorkflow(t)
	promptGraph := strings.Replace(attachmentGraph, `"file_source":{"node_id":"reader","field":"files"},`, "", 1)
	promptGraph = strings.Replace(promptGraph, "question", "question{{reader.text}}", 1)
	t.Run("user prompt validates reader operation and dependencies", func(t *testing.T) {
		for _, tt := range []struct{ name, from, to, message string }{
			{"text on images", `"operation":"list"`, `"operation":"images"`, "无效的文件读取输出"},
			{"images on files", "{{reader.text}}", "{{reader.images}}", "无效的文件读取输出"},
			{"cycle", `"edges":[]`, `"edges":[{"from_node_id":"aabbccdd","to_node_id":"reader"}]`, "循环依赖"},
			{"two file sources", `"user_prompt":"question{{reader.text}}"}`,
				`"user_prompt":"{{reader.files}}{{second.files}}"},
				{"id":"second","slug":"file_read","operation":"list","attachment_source":{"node_id":"start","field":"attachments"}}`, "只能引用一个"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				graph := strings.Replace(promptGraph, tt.from, tt.to, 1)
				if err := loadGraph(t, graph, "42").ValidateAttachmentSources(); err == nil || !strings.Contains(err.Error(), tt.message) {
					t.Fatalf("invalid user prompt accepted or diagnosed incorrectly: %v", err)
				}
			})
		}
	})
	t.Run("validation", func(t *testing.T) {
		for _, tt := range []struct {
			name, from, to, message string
		}{
			{"reader without source", `,"attachment_source":{"node_id":"start","field":"attachments"}`, "", "需要绑定开始节点"},
			{"wrong start field", `"field":"attachments"`, `"field":"text"`, "需要绑定开始节点"},
			{"start did not opt in", `"attachment_input":true`, `"attachment_input":false`, "需要绑定开始节点"},
			{"source disappeared", `"node_id":"reader"`, `"node_id":"missing"`, "文件输出"},
			{"whitespace source", `"node_id":"reader"`, `"node_id":" reader"`, "文件输出"},
			{"file source points to self", `"node_id":"reader"`, `"node_id":"aabbccdd"`, "文件输出"},
			{"unrelated producer", `"node_id":"reader"`, `"node_id":"start"`, "文件输出"},
			{"wrong source type", `"operation":"list"`, `"operation":"images"`, "文件输出"},
			{"invalid operation", `"operation":"list"`, `"operation":"unrecognized"`, "操作无效"},
			{"wrong image output", `"file_source":{"node_id":"reader","field":"files"}`, `"image_source":{"node_id":"reader","field":"images"}`, "图片输出"},
			{"legacy image grant", `"slug":"llm"`, `"slug":"llm","vision":{"enable":true,"source":"turn.attachments"}`, "通过文件读取节点"},
			{"legacy document grant", `"slug":"llm"`, `"slug":"llm","receive_documents":true`, "通过文件读取节点"},
			{"cycle through canvas edge", `"edges":[]`, `"edges":[{"from_node_id":"aabbccdd","to_node_id":"reader"}]`, "循环依赖"},
			{"cycle through template", `"operation":"list"`, `"operation":"search","inputs":{"data":[{"name":"query","value":"{{aabbccdd.answer}}"}]}`, "循环依赖"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				raw := strings.Replace(attachmentGraph, tt.from, tt.to, 1)
				g := loadGraph(t, raw, "42")
				if err := g.ValidateAttachmentSources(); err == nil || !strings.Contains(err.Error(), tt.message) {
					t.Fatalf("invalid graph accepted or diagnosed incorrectly: %v", err)
				}
				if _, err := svc.SaveAppWorkflow(f.app, "51", json.RawMessage(raw)); err == nil || !strings.Contains(err.Error(), tt.message) {
					t.Fatalf("saving invalid graph accepted or diagnosed incorrectly: %v", err)
				}
			})
		}
		linked := strings.Replace(attachmentGraph, `"edges":[]`, `"edges":[{"from_node_id":"start","to_node_id":"reader"}]`, 1)
		valid := strings.Replace(linked, `"slug":"llm"`, `"slug":"llm","receive_files":false,"receive_documents":true`, 1)
		valid = strings.Replace(valid, `"attachment_input":true`, `"attachment_input":true,"inputs":{"data":[{"name":"attachments","type":"array"}]}`, 1)
		if _, err := svc.SaveAppWorkflow(f.app, "51", json.RawMessage(valid)); err != nil {
			t.Fatal("explicit false or an ordinary business input broke the dedicated source", err)
		}
		valid = strings.ReplaceAll(strings.Replace(attachmentGraph, `"operation":"list"`, `"operation":"images"`, 1), `"file_source":{"node_id":"reader","field":"files"}`, `"image_source":{"node_id":"reader","field":"images"}`)
		if err := loadGraph(t, valid, "42").ValidateAttachmentSources(); err != nil {
			t.Fatal("image output rejected", err)
		}
		mixed := strings.Replace(mixedAttachmentGraph(), `"edges":[]`, `"edges":[{"from_node_id":"start","to_node_id":"reader"}]`, 1)
		if _, err := svc.SaveAppWorkflow(f.app, "51", json.RawMessage(mixed)); err != nil {
			t.Fatal("mixed image and file outputs rejected", err)
		}
		for _, operation := range []string{"images", "attachments"} {
			legacy := `{"nodes":[{"id":"legacy","slug":"start"},{"id":"reader","slug":"file_read","operation":"` + operation + `"}],"edges":[]}`
			if err := loadGraph(t, legacy, "42").ValidateAttachmentSources(); err == nil {
				t.Fatalf("unbound %s selector accepted without the start marker", operation)
			}
		}
	})

	t.Run("disabled readers need no source or control edge", func(t *testing.T) {
		const disabled = `{"nodes":[{"id":"start","slug":"start"},
			{"id":"missing","slug":"file_read","operation":"extract","text_only_output":true,"include_files":false,"include_images":false},
			{"id":"stale","slug":"file_read","operation":"list","include_files":false,"include_images":false,
			"attachment_source":{"node_id":"unknown","field":"files"}}],"edges":[]}`
		g := loadGraph(t, disabled, "42")
		if err := g.ValidateAttachmentSources(); err != nil {
			t.Fatal(err)
		}
		if err := g.ValidateAttachmentSourcePaths(); err != nil {
			t.Fatal(err)
		}
	})

	run := func(t *testing.T, graph string, opt workflow.RunOption) (string, []string) {
		t.Helper()
		g := loadGraph(t, graph, "42")
		ctx, cancel := context.WithTimeout(f.ctx, 4*time.Second)
		defer cancel()
		events := make(chan any, 48)
		result := workflow.RunGraph(ctx, *g, opt, events)
		if result.Err != nil {
			t.Fatal(result.Err)
		}
		var order []string
		for event := range events {
			payload, ok := event.(map[string]any)
			if !ok {
				continue
			}
			if data, ok := payload["data"].(map[string]any); ok {
				if id, ok := data["node_id"].(string); ok {
					order = append(order, payload["event"].(string)+":"+id)
				}
			}
		}
		return workflow.AssistantOutputText(*g, result), order
	}

	t.Run("structured source without canvas edge", func(t *testing.T) {
		for _, literal := range []bool{false, true} {
			out, order := run(t, attachmentGraph, workflow.RunOption{Workers: 4, CancelOnFirstError: true, LiteralStartInputs: literal})
			want := "node_started:start,node_finished:start,node_started:reader,node_finished:reader,node_started:aabbccdd,node_finished:aabbccdd"
			if out != "hello" || strings.Join(order, ",") != want || len(f.stub.calls) != 1 {
				t.Fatalf("source failed to order the consumer, output=%q events=%v calls=%d", out, order, len(f.stub.calls))
			}
			<-f.stub.calls
		}
	})

	t.Run("one mixed source schedules both dependencies once", func(t *testing.T) {
		out, order := run(t, mixedAttachmentGraph(), workflow.RunOption{Workers: 4, CancelOnFirstError: true, LiteralStartInputs: true})
		want := "node_started:start,node_finished:start,node_started:reader,node_finished:reader,node_started:aabbccdd,node_finished:aabbccdd"
		if out != "hello" || strings.Join(order, ",") != want || len(f.stub.calls) != 1 {
			t.Fatalf("mixed source did not run exactly once before the model, output=%q events=%v calls=%d", out, order, len(f.stub.calls))
		}
		<-f.stub.calls
	})

	t.Run("explicit links deduplicate overlapping source dependencies", func(t *testing.T) {
		graph := strings.Replace(attachmentGraph, `"edges":[]`, `"edges":[
			{"from_node_id":"start","to_node_id":"reader"},
			{"from_node_id":"start","to_node_id":"reader"},
			{"from_node_id":"reader","to_node_id":"aabbccdd"}]`, 1)
		out, order := run(t, graph, workflow.RunOption{Workers: 4, CancelOnFirstError: true})
		if out != "hello" || strings.Count(strings.Join(order, ","), "node_started:reader") != 1 || len(f.stub.calls) != 1 {
			t.Fatalf("overlapping edges ran more than once, output=%q events=%v calls=%d", out, order, len(f.stub.calls))
		}
		<-f.stub.calls
	})

	t.Run("source does not activate a rejected branch", func(t *testing.T) {
		const intent = `{"id":"intent","slug":"intent_recognition","provider_config":{"provider_id":"1","model_id":"2"},
			"inputs":{"data":[{"name":"query","value":"intent"}]},
			"intent_matching":[{"intent":"match","node_id":"target"},{"intent":"other","node_id":"aabbccdd"}]},`
		const output = `{"id":"target","slug":"output_message","inputs":{"data":[{"name":"output","value":"selected branch"}]}}`
		graph := strings.Replace(attachmentGraph, `{"id":"start"`, intent+`{"id":"start"`, 1)
		graph = strings.Replace(graph, `],"edges":[]`, ","+output+`],"edges":[
			{"from_node_id":"intent","to_node_id":"target"},
			{"from_node_id":"intent","to_node_id":"aabbccdd"}]`, 1)
		for _, original := range []string{graph, strings.Replace(graph, `"user_prompt":"question"`, `"user_prompt":"{{reader.text}}{{reader.files}}"`, 1)} {
			out, order := run(t, original, workflow.RunOption{Workers: 4, CancelOnFirstError: true})
			if out != "selected branch" || strings.Contains(strings.Join(order, ","), "node_started:aabbccdd") || len(f.stub.calls) != 1 {
				t.Fatalf("file dependency changed the selected control branch, output=%q events=%v calls=%d", out, order, len(f.stub.calls))
			}
			<-f.stub.calls
		}
	})
	t.Run("selected model can continue after source was skipped", func(t *testing.T) {
		const intent = `{"id":"intent","slug":"intent_recognition","provider_config":{"provider_id":"1","model_id":"2"},
			"inputs":{"data":[{"name":"query","value":"intent"}]},
			"intent_matching":[{"intent":"match","node_id":"target"},{"intent":"other","node_id":"reader"}]},`
		graph := strings.Replace(attachmentGraph, `{"id":"start"`, intent+`{"id":"start"`, 1)
		graph = strings.ReplaceAll(graph, "aabbccdd", "target")
		// Existing text interpolation recognizes hexadecimal IDs. Use an explicit
		// answer independent of that legacy syntax to verify the selected node ran.
		graph = strings.Replace(graph, "{{target.answer}}", "selected branch", 1)
		graph = strings.Replace(graph, `"edges":[]`, `"edges":[
			{"from_node_id":"intent","to_node_id":"target"},
			{"from_node_id":"intent","to_node_id":"reader"},
			{"from_node_id":"target","to_node_id":"final"}]`, 1)
		out, order := run(t, graph, workflow.RunOption{Workers: 4, CancelOnFirstError: true})
		events := strings.Join(order, ",")
		if out != "selected branch" || strings.Contains(events, "node_started:reader") ||
			!strings.Contains(events, "node_started:target") || len(f.stub.calls) != 2 {
			t.Fatalf("skipping the file source changed control flow, output=%q events=%v calls=%d", out, order, len(f.stub.calls))
		}
		<-f.stub.calls
		req := <-f.stub.calls
		if req.UserPrompt != "question" || len(req.Images) != 0 {
			t.Fatal("skipped reader replaced the selected model input")
		}
	})

}
