package workflow_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/services/attachments"
	wf "github.com/allotroper/floqex/api/app/services/workflowruntime"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/file_read"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
)

func TestWorkflowFileInputs(t *testing.T) {
	graph := func(t *testing.T, fields, source string) *workflow.Graph {
		t.Helper()
		raw := `{"nodes":[{"id":"start","slug":"start","inputs":{"data":[` + fields + `]}},
            {"id":"reader","slug":"file_read","operation":"extract","attachment_source":{"node_id":"start","field":"` + source + `"}}]}`
		var g workflow.Graph
		if err := json.Unmarshal([]byte(raw), &g); err != nil {
			t.Fatal(err)
		}
		return &g
	}
	for _, kind := range []string{"file", "array[file]"} {
		t.Run(kind, func(t *testing.T) {
			g := graph(t, `{"name":"合同","type":"`+kind+`"}`, "合同")
			if err := g.ValidateAttachmentSources(); err != nil {
				t.Fatal(err)
			}
			if err := wf.CheckTurnInputs(g, &base.Inputs{Data: []base.Input{{Name: "合同", Value: "untrusted"}}}, false); err == nil {
				t.Fatal("accepted a raw business value for a file parameter")
			}
			if workflow.AssignStartNodeInputs(g, &base.Inputs{}) != 1 {
				t.Fatal("start not found")
			}
			if err := g.ValidateAttachmentSources(); err != nil {
				t.Fatal("lost declaration on binding", err)
			}
			reader := g.Nodes[1].(*file_read.Node)
			refs := attachments.Inputs{{Type: "file", FileID: "first"}}
			if err := wf.BindTurnAttachments(nil, g, attachments.Run{}, refs); err != nil || reader.Files == nil {
				t.Fatal("single target did not accept unlabelled upload", err)
			}
			refs = append(refs, attachments.Input{Type: "image", Field: "合同", FileID: "second"})
			if err := wf.BindTurnAttachments(nil, g, attachments.Run{}, refs); (err == nil) != (kind == "array[file]") {
				t.Fatal("mixed upload count was not checked", err)
			}
			no := false
			reader.IncludeImages = &no
			if err := wf.BindTurnAttachments(nil, g, attachments.Run{}, refs[1:]); err == nil {
				t.Fatal("image passed a file-only reader")
			}
			g.Nodes = append(g.Nodes, &llm.Node{Node: base.Node{ID: "model", Slug: "llm"}, UserPrompt: "{{start.合同}}"})
			if err := g.ValidateAttachmentSources(); err == nil {
				t.Fatal("raw file accepted in model prompt")
			}
		})
	}
	for _, fields := range []string{
		`{"name":"contract","type":"array"}`,
		`{"name":"contract","type":"file","value":"fake"}`,
		`{"name":"contract","type":"file"},{"name":"contract","type":"string"}`,
		`{"name":"contract","type":"file"},{"name":"text","type":"file"}`,
		`{"name":"contract","type":"file"},{"name":"a.b","type":"array[file]"}`,
	} {
		if graph(t, fields, "contract").ValidateAttachmentSources() == nil {
			t.Errorf("accepted %s", fields)
		}
	}
	t.Run("Agent forwarding", func(t *testing.T) {
		const raw = `{"workflow":{"graph":{"nodes":[
            {"id":"start","slug":"start","inputs":{"data":[{"name":"contract","type":"file"},{"name":"references","type":"array[file]"}]}},
            {"id":"r","slug":"file_read","operation":"extract","attachment_source":{"node_id":"start","field":"contract"}},
            {"id":"s","slug":"file_read","operation":"extract","include_files":false,"attachment_source":{"node_id":"start","field":"references"}},
            {"id":"out","slug":"output_message"}
        ]}}}`
		prepare := func(raw string, files []string, images []string) error {
			snapshot := json.RawMessage(raw)
			req := wf.Request{FileIDs: files, ImageIDs: images}
			if len(files) > 0 {
				req.LoadFiles = &attachments.FileAccess{Current: true}
			}
			if len(images) > 0 {
				req.ImageAccess = &attachments.ImageAccess{}
			}
			_, _, err := wf.Prepare(nil, core_app_release.CoreAppRelease{OverrideConfigs: &snapshot}, req)
			return err
		}
		if err := prepare(raw, []string{"one"}, nil); err != nil {
			t.Fatal(err)
		}
		if err := prepare(raw, []string{"one", "two"}, nil); err == nil {
			t.Fatal("agent bypassed single file limit")
		}
		if err := prepare(raw, nil, []string{"one"}); err == nil {
			t.Fatal("agent broadcast an image across parameters")
		}
		separate := strings.Replace(raw, `"id":"r"`, `"id":"r","include_images":false`, 1)
		if err := prepare(separate, []string{"one"}, []string{"two", "three"}); err != nil {
			t.Fatal("unique per-kind receivers denied", err)
		}
	})
	forged := graph(t, `{"name":"contract","type":"string"}`, "contract")
	workflow.AssignStartNodeInputs(forged, &base.Inputs{Data: []base.Input{{Name: "contract", Type: "file"}}})
	if forged.ValidateAttachmentSources() == nil {
		t.Fatal("turn inputs granted a reader access")
	}
	fresh, err := json.Marshal(workflow.GetDefaultWorkflowGraph())
	if err != nil || strings.Contains(string(fresh), "attachment_input") {
		t.Fatal("new starts still have a separate attachment flag", err)
	}
}
