package workflow_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	svc "github.com/allotroper/floqex/api/app/services/workflow"
	wf "github.com/allotroper/floqex/api/app/services/workflowruntime"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
)

func TestWorkflowDocuments(t *testing.T) {
	f := setupSkillWorkflow(t)
	const graph = `{"nodes":[
		{"slug":"start","id":"11111111","inputs":{"data":[{"name":"text","type":"string","required":true},{"name":"documents","type":"string","required":true}]}},
		{"slug":"llm","id":"aabbccdd","provider_config":{"provider_id":"1","model_id":"2"},
		 "system_prompt":"summarize","user_prompt":"{{11111111.text}}","receive_documents":true},
		{"slug":"llm","id":"aabbccff","provider_config":{"provider_id":"1","model_id":"2"},
		 "user_prompt":"{{aabbccdd.answer}} {{11111111.documents}}"},
		{"slug":"output_message","id":"bbbbbbbb","inputs":{"data":[{"name":"output","value":"{{aabbccff.answer}}"}]}}
	],"edges":[]}`
	const content = "private document {{11111111.documents}}\n{{aabbccff.answer}}"
	var reads atomic.Int32
	load := func(context.Context) (string, error) {
		reads.Add(1)
		return content, nil
	}
	// The model fixture does not advertise vision. A document must not
	// require a different protocol or grant access to images.
	g := loadGraph(t, graph, "42")
	if !wf.AcceptsDocuments(g) || wf.AcceptsImages(g) || wf.BindDocuments(g, load) != nil {
		t.Fatal("document declaration lost during graph cloning")
	}
	missing, _ := workflow.ParseRunInputs(json.RawMessage(`{}`))
	if err := wf.CheckTurnInputs(g, missing, true); err == nil {
		t.Fatal("file bypassed required business input")
	}
	inputs, _ := workflow.ParseRunInputs(json.RawMessage(`{"documents":"ordinary"}`))
	if err := wf.CheckTurnInputs(g, inputs, true); err != nil || workflow.AssignStartNodeInputs(g, inputs) != 1 {
		t.Fatal("document-only input denied", err)
	}
	noLeak := func(value any) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil || strings.Contains(string(raw), "private document") {
			t.Fatal("transient document leaked into serialized graph, events or results", err)
		}
	}
	run := func(g *workflow.Graph, want string, count int32) {
		t.Helper()
		ctx, cancel := context.WithTimeout(f.ctx, 5*time.Second)
		defer cancel()
		events := make(chan any, 32)
		reads.Store(0)
		res := workflow.RunGraph(ctx, *g, wf.RunOptions("50", "doc"), events)
		if res.Err != nil || workflow.AssistantOutputText(*g, res) != "hello" || len(f.stub.calls) != 2 || reads.Load() != count {
			t.Fatalf("bad document workflow: %v, reads=%d", res.Err, reads.Load())
		}
		first, second := <-f.stub.calls, <-f.stub.calls
		if first.UserPrompt != want || first.SystemPrompt != "summarize" || first.Prompt != "" || len(first.Images) != 0 ||
			second.UserPrompt != "hello ordinary" || len(second.Images) != 0 {
			t.Fatal("incorrect document recipient, template expansion, or business variable")
		}
		for event := range events {
			noLeak(event)
		}
		noLeak(g)
		noLeak(res.ByNode)
	}
	if reads.Load() != 0 {
		t.Fatal("document loaded before execution")
	}
	run(g, content, 1)
	if _, err := svc.SaveAppWorkflow(f.app, "51", json.RawMessage(graph)); err != nil {
		t.Fatal(err)
	}
	release, err := svc.PublishAppWorkflow(f.app, "51")
	if err != nil || release.VersionID == nil {
		t.Fatal("document publication failed", err)
	}
	spec, err := wf.Inspect(f.db, "42", "50", *release.VersionID)
	if err != nil || !spec.AcceptsDocuments || spec.AcceptsImages {
		t.Fatal("invalid document metadata for pinned workflow", err)
	}
	req := wf.Request{WorkspaceID: "42", AppID: "50", UserID: "51", MemberID: "51", ConversationID: "123", Text: "question", Inputs: map[string]any{"documents": "ordinary"}, LoadDocuments: load}
	g, start, err := wf.Prepare(f.db, release, req)
	if err != nil || !start.AcceptsDocuments || start.AcceptsImages {
		t.Fatal("release did not retain document capability", err)
	}
	run(g, "question\n\n"+content, 1)
	req.LoadDocuments = nil
	g, _, err = wf.Prepare(f.db, release, req)
	if err != nil {
		t.Fatal(err)
	}
	run(g, "question", 0)
	req.LoadDocuments = func(context.Context) (string, error) { return "", errors.New(content) }
	g, _, err = wf.Prepare(f.db, release, req)
	if err != nil {
		t.Fatal(err)
	}
	res := workflow.RunGraph(f.ctx, *g, wf.RunOptions("50", "failed"), nil)
	if res.Err == nil || strings.Contains(res.Err.Error(), "private document") || len(f.stub.calls) != 0 {
		t.Fatal("failed document read leaked data or fell back to text")
	}
	noLeak(res.ByNode)
	plain := loadGraph(t, strings.Replace(graph, `,"receive_documents":true`, "", 1), "42")
	if wf.AcceptsDocuments(plain) || wf.BindDocuments(plain, load) == nil {
		t.Fatal("ordinary documents parameter granted access to attachments")
	}
	if err := wf.BindImages(f.db, g, "42", func(context.Context) ([]*pb.ImageInput, error) { return nil, nil }); err == nil {
		t.Fatal("document permission granted image access")
	}
	if err := wf.BindDocuments(g, nil); err != nil || g.Nodes[1].(*llm.Node).LoadDocuments != nil {
		t.Fatal("resetting a run retained document access")
	}
}
