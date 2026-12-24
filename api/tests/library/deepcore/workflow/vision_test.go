package workflow_test

import (
	"context"
	"encoding/base64"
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
	"google.golang.org/protobuf/proto"
)

func (s *inferenceStub) ChatGenerateStreamWorkerV2(req *pb.ChatGenerateWorkerRequest, stream pb.InferenceService_ChatGenerateStreamWorkerV2Server) error {
	if len(req.GetImages()) == 0 {
		return errors.New("unexpected image RPC for text")
	}
	s.calls <- req
	return stream.Send(&pb.ChatGenerateWorkerResponse{Answer: "compared", Done: true})
}

func TestVisionWorkflow(t *testing.T) {
	f := setupSkillWorkflow(t)
	const config = `"vision":{"enable":true,"source":"turn.attachments"}`
	const graph = `{"nodes":[
		{"slug":"start","id":"11111111","stream":true,"inputs":{"data":[{"name":"text","type":"string"},{"name":"files","type":"string"}]}},
		{"slug":"llm","id":"aabbccdd","provider_config":{"provider_id":"1","model_id":"2"},
		 "system_prompt":"compare","user_prompt":"{{11111111.text}}",` + config + `},
		{"slug":"llm","id":"aabbccff","provider_config":{"provider_id":"1","model_id":"2"},
		 "user_prompt":"{{aabbccdd.answer}} {{11111111.files}}"},
		{"slug":"output_message","id":"bbbbbbbb","inputs":{"data":[{"name":"output","value":"{{aabbccff.answer}}"}]}}
	],"edges":[]}`
	save := func(raw string) {
		t.Helper()
		if _, err := svc.SaveAppWorkflow(f.app, "51", json.RawMessage(raw)); err != nil {
			t.Fatal(err)
		}
	}
	draft := func() *workflow.Graph {
		t.Helper()
		d, err := svc.GetAppWorkflow(f.app)
		if err != nil {
			t.Fatal(err)
		}
		g, err := d.GraphData.Clone()
		if err != nil {
			t.Fatal(err)
		}
		workflow.AssignGraphRunContext(g, workflow.RunContext{WorkspaceID: "42", AppID: "50", UserID: "51"})
		inputs, err := workflow.ParseRunInputs(json.RawMessage(`{"files":"ordinary","text":""}`))
		if err != nil || workflow.AssignStartNodeInputs(g, inputs) != 1 {
			t.Fatal("missing start node")
		}
		return g
	}
	setVision := func(enabled bool) {
		t.Helper()
		raw, err := json.Marshal(map[string]any{"supports_vision": enabled})
		if err != nil {
			t.Fatal(err)
		}
		if err = f.db.Table("core_provider_models").Where("id=?", "2").Update("configs", raw).Error; err != nil {
			t.Fatal(err)
		}
	}
	var reads atomic.Int32
	images := []*pb.ImageInput{{MimeType: "image/png", Data: []byte("private-image-A"), Source: "turn", Ordinal: 1}, {MimeType: "image/webp", Data: []byte("private-image-B"), Source: "turn", Ordinal: 2}}
	load := func(context.Context) ([]*pb.ImageInput, error) {
		reads.Add(1)
		return images, nil
	}
	run := func(g *workflow.Graph, opt workflow.RunOption, wantImages bool) {
		t.Helper()
		ctx, cancel := context.WithTimeout(f.ctx, 4*time.Second)
		defer cancel()
		events := make(chan any, 32)
		reads.Store(0)
		res := workflow.RunGraph(ctx, *g, opt, events)
		if res.Err != nil || workflow.AssistantOutputText(*g, res) != "hello" || len(f.stub.calls) != 2 {
			t.Fatalf("expected a complete two-node answer, calls=%d, err=%v", len(f.stub.calls), res.Err)
		}
		first, second := <-f.stub.calls, <-f.stub.calls
		if first.SystemPrompt != "compare" || len(second.Images) != 0 {
			t.Fatal("incorrect routing to the two model nodes")
		}
		if wantImages {
			if reads.Load() != 1 || first.UserPrompt != "" || len(first.Images) != 2 || !proto.Equal(first.Images[0], images[0]) || !proto.Equal(first.Images[1], images[1]) || second.UserPrompt != "compared ordinary" {
				t.Fatal("pure image input or ordinary files parameter was lost")
			}
		} else if reads.Load() != 0 || len(first.Images) != 0 || first.UserPrompt != "text only" || second.UserPrompt != "hello ordinary" {
			t.Fatal("text-only request retained a previous image or lost a parameter")
		}
		checkPublic := func(value any) {
			t.Helper()
			data, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			for _, img := range images {
				if strings.Contains(string(data), base64.StdEncoding.EncodeToString(img.Data)) || strings.Contains(string(data), string(img.Data)) {
					t.Fatal("image data leaked outside model call")
				}
			}
		}
		for event := range events {
			checkPublic(event)
		}
		checkPublic(g)
		checkPublic(res.ByNode)
	}

	save(graph)
	if _, err := svc.PublishAppWorkflow(f.app, "51"); err == nil {
		t.Fatal("published image node without model capability")
	}
	setVision(true)
	g := draft()
	if err := wf.BindImages(f.db, g, "42", load); err != nil {
		t.Fatal(err)
	}
	if reads.Load() != 0 {
		t.Fatal("read during binding")
	}
	run(g, workflow.RunOption{CancelOnFirstError: true, EmitOutputNodeEvents: true}, true)
	first, err := svc.PublishAppWorkflow(f.app, "51")
	if err != nil {
		t.Fatal(err)
	}
	// Legacy Vision configs have no explicit source. Saving them must preserve
	// resolution and variables without implicitly granting image access.
	old := strings.Replace(graph, config, `"Vision":{"enable":true,"Configs":{"resolution":"auto","variables":["files"]}}`, 1)
	save(old)
	next := draft()
	if next.Nodes[1].(*llm.Node).Vision.Configs.Resolution != "auto" || wf.AcceptsImages(next) || wf.BindImages(f.db, next, "42", load) == nil {
		t.Fatal("legacy draft acquired image permission or lost settings")
	}
	req := wf.Request{WorkspaceID: "42", AppID: "50", UserID: "51", MemberID: "51", ConversationID: "123", Inputs: map[string]any{"files": "ordinary"}, LoadImages: load}
	published, _, err := wf.Prepare(f.db, first, req)
	if err != nil {
		t.Fatal(err)
	}
	run(published, wf.RunOptions("50", "run1"), true)
	req.LoadImages = nil
	req.Text = "text only"
	noImages, _, err := wf.Prepare(f.db, first, req)
	if err != nil {
		t.Fatal(err)
	}
	run(noImages, wf.RunOptions("50", "run2"), false)
	second, err := svc.PublishAppWorkflow(f.app, "51")
	if err != nil {
		t.Fatal(err)
	}
	compatible, _, err := wf.Prepare(f.db, second, req)
	if err != nil {
		t.Fatal(err)
	}
	run(compatible, wf.RunOptions("50", "run3"), false)
	req.LoadImages = load
	if _, _, err = wf.Prepare(f.db, second, req); err == nil {
		t.Fatal("re-published legacy draft still accepted images")
	}
	if first.VersionID == nil || second.VersionID == nil || *first.VersionID == *second.VersionID {
		t.Fatal("missing immutable workflow versions")
	}
	// The Agent pins a specific version. A newer release that changed its
	// bindings cannot grant or revoke access on that older snapshot.
	req.VersionID, req.RunID, req.Text = *first.VersionID, "bound-workflow", ""
	if err = wf.CheckVision(f.db, req.WorkspaceID, req.AppID, req.VersionID); err != nil {
		t.Fatalf("pinned version lost its image source: %v", err)
	}
	if wf.CheckVision(f.db, req.WorkspaceID, req.AppID, *second.VersionID) == nil ||
		wf.CheckVision(f.db, "43", req.AppID, req.VersionID) == nil ||
		wf.CheckVision(f.db, req.WorkspaceID, "99", req.VersionID) == nil {
		t.Fatal("version inherited image access from another snapshot, workspace or application")
	}
	reads.Store(0)
	result, err := wf.Execute(f.ctx, f.db, req)
	if err != nil || result.Text != "hello" || reads.Load() != 1 || len(f.stub.calls) != 2 {
		t.Fatalf("bound workflow did not run its pinned version: %v", err)
	}
	if len((<-f.stub.calls).Images) != 2 || len((<-f.stub.calls).Images) != 0 {
		t.Fatal("bound workflow unexpectedly changed image recipients")
	}
	setVision(false)
	if _, _, err = wf.Prepare(f.db, first, req); err == nil || wf.CheckVision(f.db, req.WorkspaceID, req.AppID, req.VersionID) == nil {
		t.Fatal("revoked capability was not rechecked for the earlier release")
	}
	setVision(true)
	if err := f.db.Table("core_app_releases").Where("app_id=?", req.AppID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := wf.Execute(f.ctx, f.db, req); err == nil || reads.Load() != 1 || len(f.stub.calls) != 0 {
		t.Fatal("disabled workflow still used images via its pinned version")
	}

	t.Run("skipped-branch", func(t *testing.T) {
		g := loadGraph(t, `{"nodes":[
			{"slug":"start","id":"11111111"},
			{"slug":"intent_recognition","id":"cccccccc","provider_config":{"provider_id":"1","model_id":"2"},
			 "inputs":{"data":[{"name":"query","value":"intent"}]},
			 "intent_matching":[{"intent":"match","node_id":"target"},{"intent":"other","node_id":"aabbccdd"}]},
			{"slug":"llm","id":"aabbccdd","provider_config":{"provider_id":"1","model_id":"2"},"receive_documents":true,`+config+`},
			{"slug":"output_message","id":"target","inputs":{"data":[{"name":"output","value":"text path"}]}}
		],"edges":[{"from_node_id":"cccccccc","to_node_id":"target"},{"from_node_id":"cccccccc","to_node_id":"aabbccdd"}]}`, "42")
		if err := wf.BindImages(f.db, g, "42", load); err != nil {
			t.Fatal(err)
		}
		if err := wf.BindDocuments(g, func(context.Context) (string, error) {
			reads.Add(1)
			return "unexpected", nil
		}); err != nil {
			t.Fatal(err)
		}
		reads.Store(0)
		result := workflow.RunGraph(f.ctx, *g, wf.RunOptions("50", "skip"), nil)
		if result.Err != nil || reads.Load() != 0 || len(f.stub.calls) != 1 || len((<-f.stub.calls).Images) != 0 {
			t.Fatalf("skipped model read an attachment or graph failed: %v", result.Err)
		}
	})
}
