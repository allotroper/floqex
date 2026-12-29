package workflow_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/attachments"
	svc "github.com/allotroper/floqex/api/app/services/workflow"
	wf "github.com/allotroper/floqex/api/app/services/workflowruntime"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/file_read"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
)

func TestWorkflowDocuments(t *testing.T) {
	t.Run("new template and legacy file readers", func(t *testing.T) {
		var template *file_read.Node
		for _, node := range svc.GetNodeObjects() {
			if reader, ok := node.(*file_read.Node); ok {
				if template != nil {
					t.Fatal("duplicate file reader in the node palette")
				}
				template = reader
			}
		}
		if template == nil || !template.HasTextOnlyOutput() || !template.ReadsFiles() || template.ReadsImages() ||
			template.IncludeImages == nil || template.Inputs != nil || template.Outputs == nil ||
			len(template.Outputs.Data) != 1 || template.Outputs.Data[0].Name != "text" || template.Outputs.Data[0].Type != "array" {
			t.Fatal("new readers must expose just text and default to files without operation parameters")
		}
		for _, tc := range []struct {
			name, config  string
			images, files bool
		}{
			{"legacy default", "", false, true},
			{"files", `,"operation":"list"`, false, true},
			{"images", `,"operation":"images"`, true, false},
			{"both", `,"operation":"attachments"`, true, true},
			{"extract files", `,"operation":"extract","include_images":false,"include_files":true`, false, true},
			{"extract both", `,"operation":"extract","include_images":true,"include_files":true`, true, true},
			{"explicit image override", `,"operation":"list","include_images":true,"include_files":false`, true, false},
			{"explicit file override", `,"operation":"attachments","include_images":false,"include_files":true`, false, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				raw := `{"nodes":[{"slug":"start","id":"start","attachment_input":true},
					{"slug":"file_read","id":"reader","attachment_source":{"node_id":"start","field":"attachments"}` + tc.config + `}],"edges":[]}`
				g := loadGraph(t, raw, "42")
				if err := g.ValidateAttachmentSources(); err != nil || wf.AcceptsImages(g) != tc.images || wf.AcceptsFiles(g) != tc.files {
					t.Fatal("reader capabilities do not match operation", err)
				}
				start, err := wf.PublishedStart([]byte(`{"workflow":{"graph":` + raw + `}}`))
				if err != nil || start.AcceptsImages != tc.images || start.AcceptsFiles != tc.files {
					t.Fatal("catalog and runtime capabilities differ", err)
				}
			})
		}
		disabled := `{"workflow":{"graph":{"nodes":[{"slug":"start","id":"start","attachment_input":true},
			{"slug":"file_read","id":"reader","operation":"attachments","include_images":false,"include_files":false}],"edges":[]}}}`
		spec, err := wf.PublishedStart([]byte(disabled))
		if err != nil || spec.AcceptsImages || spec.AcceptsFiles {
			t.Fatalf("a disabled reader should allow the workflow without granting attachment access: %v", err)
		}
	})
	t.Run("missing-file-policy", func(t *testing.T) {
		for _, operation := range []string{"list", "read", "search", "parse"} {
			t.Run(operation, func(t *testing.T) {
				node := file_read.Create()
				if err := json.Unmarshal([]byte(`{"operation":"`+operation+`","required":true}`), node); err != nil {
					t.Fatal(err)
				}
				result := node.Run(t.Context()).Final()
				outputs := make(map[string]any)
				if result.Outputs != nil {
					for _, field := range result.Outputs.Data {
						outputs[field.Name] = *field.Value
					}
				}
				raw, err := json.Marshal(outputs)
				if result.Status != base.RunStatusSuccess || err != nil ||
					string(raw) != `{"files":[],"result":{},"results":[],"text":""}` {
					t.Fatalf("missing file with a legacy required flag: status=%s results=%s", result.Status, raw)
				}
			})
		}
	})
	f := setupSkillWorkflow(t)
	const graph = `{"nodes":[
		{"slug":"start","id":"11111111","inputs":{"data":[{"name":"text","type":"string","required":true},{"name":"documents","type":"string","required":true}]}},
		{"slug":"llm","id":"aabbccdd","provider_config":{"provider_id":"1","model_id":"2"},
		 "system_prompt":"summarize","user_prompt":"{{11111111.text}}","receive_documents":true},
		{"slug":"llm","id":"aabbccff","provider_config":{"provider_id":"1","model_id":"2"},
		 "user_prompt":"{{aabbccdd.answer}} {{11111111.documents}}"},
		{"slug":"output_message","id":"bbbbbbbb","inputs":{"data":[{"name":"output","value":"{{aabbccff.answer}}"}]}}
	],"edges":[]}`
	g := loadGraph(t, graph, "42")
	if !wf.AcceptsFiles(g) || !wf.AcceptsDocuments(g) || wf.AcceptsImages(g) {
		t.Fatal("legacy document declaration failed to enable file tools")
	}
	missing, _ := workflow.ParseRunInputs(json.RawMessage(`{}`))
	if err := wf.CheckTurnInputs(g, missing, true); err == nil {
		t.Fatal("files bypassed a required business input")
	}
	if _, err := svc.SaveAppWorkflow(f.app, "51", json.RawMessage(graph)); err != nil {
		t.Fatal(err)
	}
	release, err := svc.PublishAppWorkflow(f.app, "51")
	if err != nil || release.VersionID == nil {
		t.Fatal("legacy publication failed", err)
	}
	spec, err := wf.Inspect(f.db, "42", "50", *release.VersionID)
	if err != nil || !spec.AcceptsFiles || !spec.AcceptsDocuments || spec.AcceptsImages {
		t.Fatal("invalid file metadata for pinned workflow", err)
	}
	req := wf.Request{WorkspaceID: "42", AppID: "50", UserID: "51", MemberID: "51", ConversationID: "123", Text: "question", Inputs: map[string]any{"documents": "ordinary"}}
	g, start, err := wf.Prepare(f.db, release, req)
	if err != nil || !start.AcceptsFiles || !start.AcceptsDocuments || start.AcceptsImages {
		t.Fatal("release did not retain the legacy file capability", err)
	}
	ctx, cancel := context.WithTimeout(f.ctx, 5*time.Second)
	defer cancel()
	res := workflow.RunGraph(ctx, *g, wf.RunOptions("50", "doc"), nil)
	if res.Err != nil || workflow.AssistantOutputText(*g, res) != "hello" || len(f.stub.calls) != 2 {
		t.Fatal("ordinary workflow failed", res.Err)
	}
	first, second := <-f.stub.calls, <-f.stub.calls
	if first.UserPrompt != "question" || first.SystemPrompt != "summarize" || first.Prompt != "" || len(first.Images) != 0 ||
		second.UserPrompt != "hello ordinary" || len(second.Images) != 0 {
		t.Fatal("unexpected content or attachment permission in an ordinary request")
	}

	// An invalid scope must fail before model execution. The ordinary start
	// parameter named documents cannot grant a different node authorization.
	req.LoadFiles = &attachments.FileAccess{Current: true}
	g, _, err = wf.Prepare(f.db, release, req)
	if err != nil {
		t.Fatal(err)
	}
	if g.Nodes[1].(*llm.Node).Files != req.LoadFiles || g.Nodes[2].(*llm.Node).Files != nil {
		t.Fatal("file grant applied to the wrong node")
	}
	clone, err := g.Clone()
	if err != nil || clone.Nodes[1].(*llm.Node).Files != nil {
		t.Fatal("file access was serialized into the graph", err)
	}
	if res := workflow.RunGraph(ctx, *g, wf.RunOptions("50", "unauthorized"), nil); res.Err == nil || len(f.stub.calls) != 0 {
		t.Fatal("invalid file scope reached the model")
	}
	plain := loadGraph(t, strings.Replace(graph, `,"receive_documents":true`, "", 1), "42")
	if wf.AcceptsFiles(plain) || wf.BindFiles(plain, req.LoadFiles) == nil {
		t.Fatal("ordinary documents parameter granted access to attachments")
	}
	disabled := loadGraph(t, strings.Replace(graph, `"receive_documents":true`, `"receive_files":false,"receive_documents":true`, 1), "42")
	if wf.AcceptsFiles(disabled) || wf.AcceptsDocuments(disabled) {
		t.Fatal("explicit file denial did not override the legacy field")
	}
	if err := wf.BindImages(f.db, g, "42", func(context.Context) ([]*pb.ImageInput, error) { return nil, nil }); err == nil {
		t.Fatal("file permission granted image access")
	}
	if err := wf.BindFiles(g, nil); err != nil || g.Nodes[1].(*llm.Node).Files != nil {
		t.Fatal("resetting a run retained file access")
	}
}
