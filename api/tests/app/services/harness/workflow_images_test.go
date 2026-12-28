package harness_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/models/attachment"
	model "github.com/allotroper/floqex/api/app/models/harness"
	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	dbglobal "github.com/allotroper/floqex/api/library/database"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	rpc "github.com/allotroper/floqex/api/library/grpc"
	"github.com/allotroper/floqex/api/tests/internal/chatimages"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
)

type boundWorkflowProbe struct {
	pb.UnimplementedInferenceServiceServer
	calls chan *pb.ChatGenerateWorkerRequest
	files chan *pb.HarnessRoundRequest
}

func (s *boundWorkflowProbe) ChatGenerateStreamWorker(r *pb.ChatGenerateWorkerRequest, stream pb.InferenceService_ChatGenerateStreamWorkerServer) error {
	s.calls <- r
	return stream.Send(&pb.ChatGenerateWorkerResponse{Answer: "summary", Done: true})
}

func (s *boundWorkflowProbe) ChatGenerateStreamWorkerV2(r *pb.ChatGenerateWorkerRequest, stream pb.InferenceService_ChatGenerateStreamWorkerV2Server) error {
	s.calls <- r
	return stream.Send(&pb.ChatGenerateWorkerResponse{Answer: "compared", Done: true})
}

func (s *boundWorkflowProbe) fileRound(r *pb.HarnessRoundRequest) *pb.HarnessRoundResponse {
	s.files <- r
	if len(r.History) != 0 {
		return &pb.HarnessRoundResponse{Done: true, Turn: &pb.HarnessTurn{Text: "file summary"}}
	}
	var rows []offeredFileRef
	for _, line := range strings.Split(r.GetModel().GetUserPrompt(), "\n") {
		if json.Unmarshal([]byte(line), &rows) == nil && len(rows) > 0 {
			break
		}
	}
	turn := &pb.HarnessTurn{}
	for i, row := range rows {
		if !strings.HasPrefix(row.ID, "f_") {
			continue
		}
		call := fileCall("read-"+string(rune('a'+i)), "read_file", map[string]any{"file_id": row.ID})
		turn.Calls = append(turn.Calls, &pb.HarnessCall{Id: call.ID, Name: call.Name, Arguments: call.Arguments})
	}
	if len(turn.Calls) == 0 {
		turn.Text = "missing file metadata"
	}
	return &pb.HarnessRoundResponse{Done: true, Turn: turn}
}

func (s *boundWorkflowProbe) HarnessRoundStream(r *pb.HarnessRoundRequest, stream pb.InferenceService_HarnessRoundStreamServer) error {
	return stream.Send(s.fileRound(r))
}

func (s *boundWorkflowProbe) HarnessRoundStreamV2(r *pb.HarnessRoundRequest, stream pb.InferenceService_HarnessRoundStreamV2Server) error {
	return stream.Send(s.fileRound(r))
}

func (s *boundWorkflowProbe) HarnessRound(_ context.Context, r *pb.HarnessRoundRequest) (*pb.HarnessRoundResponse, error) {
	return s.fileRound(r), nil
}

func (s *boundWorkflowProbe) HarnessRoundV2(_ context.Context, r *pb.HarnessRoundRequest) (*pb.HarnessRoundResponse, error) {
	return s.fileRound(r), nil
}

func boundWorkflowRPC(t *testing.T) *boundWorkflowProbe {
	t.Helper()
	stub := &boundWorkflowProbe{calls: make(chan *pb.ChatGenerateWorkerRequest, 8), files: make(chan *pb.HarnessRoundRequest, 8)}
	server := grpc.NewServer(grpc.WaitForHandlers(true))
	pb.RegisterInferenceServiceServer(server, stub)
	listener := bufconn.Listen(1 << 20)
	stopped := make(chan struct{})
	go func() { defer close(stopped); _ = server.Serve(listener) }()
	t.Cleanup(func() { server.Stop(); listener.Close(); <-stopped })
	conn, err := grpc.NewClient("passthrough:///inference", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	prev := rpc.Connection
	rpc.Connection = conn
	t.Cleanup(func() { conn.Close(); rpc.Connection = prev })
	return stub
}

func TestAgentBoundWorkflowImages(t *testing.T) {
	ctx := chatimages.Context(t)
	db := database(t)
	prev := dbglobal.DB
	dbglobal.DB = db
	t.Cleanup(func() { dbglobal.DB = prev })
	calls := boundWorkflowRPC(t).calls
	c := workflowFixture(t, db)
	enableImages(t, db)
	workflowSQL(t, db, "UPDATE core_providers SET secret_config=? WHERE id=40", []byte(`{"host":"https://gateway.invalid/v1","secret_key":"test-only"}`))
	const vision = `{"workflow":{"graph":{"nodes":[
		{"id":"aabbccdd","slug":"start"},
		{"id":"cccccccc","slug":"llm","provider_config":{"provider_id":"40","model_id":"41"},
		 "user_prompt":"{{aabbccdd.text}}","vision":{"enable":true,"source":"turn.attachments"}},
		{"id":"bbbbbbbb","slug":"output_message","inputs":{"data":[{"name":"output","value":"{{cccccccc.answer}}"}]}}
	],"edges":[]}}}`
	workflowSQL(t, db, "UPDATE core_app_versions SET snapshot=? WHERE id=60", vision)
	c.Workflows.Manual = []cfg.WorkflowBinding{bindWorkflow("compare", "direct", "61"), bindWorkflow("plain", "direct", "60")}
	c.Workflows.Manual[0].ForwardImages = true
	c = save(t, db, owner, c)
	if _, err := cfg.Publish(db, owner, c.Revision); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatal("allowed forwarding to a snapshot with no image receiver", err)
	}
	c.Workflows.Manual[0].VersionID = "60"
	publish(t, db, owner, save(t, db, owner, c))
	s := agentService(t, db, func(llm.Request) (llm.Turn, error) {
		t.Error("manual direct execution unexpectedly invoked the Agent model")
		return llm.Turn{}, nil
	})
	inputs := uploadImages(t, ctx, db, member, model.OriginPlaza)
	in := harness.Submission{RequestID: "blocked", Attachments: inputs, Workflow: &cfg.WorkflowChoice{BindingID: "plain"}}
	if _, err := s.SubmitAgent(ctx, member, model.OriginPlaza, in); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatal("an ungranted binding inherited permission from the same workflow", err)
	}
	in.RequestID = "forged"
	in.Workflow = &cfg.WorkflowChoice{BindingID: "compare", Inputs: map[string]any{"attachments": inputs}}
	if _, err := s.SubmitAgent(ctx, member, model.OriginPlaza, in); err == nil {
		t.Fatal("workflow arguments could supply private attachments")
	}
	count(t, db, &attachment.Ref{}, 0)
	in.RequestID, in.Workflow.Inputs = "compare", nil
	v, err := s.SubmitAgent(ctx, member, model.OriginPlaza, in)
	if err != nil {
		t.Fatal(err)
	}
	// Changing the active release must not redirect a queued Agent task.
	workflowSQL(t, db, "UPDATE core_app_releases SET version_id=61 WHERE app_id=50")
	imageSteps(t, ctx, s, 1)
	out := snapshot(t, s, member, v.RunID)
	if out.Status != harness.Succeeded || out.Answer != "compared" || len(calls) != 1 {
		t.Fatalf("bound image workflow status=%s error=%s calls=%d", out.Status, out.ErrorCode, len(calls))
	}
	r := <-calls
	if r.UserPrompt != "" || r.SystemPrompt != "" || len(r.Images) != 2 {
		t.Fatal("lost pure image input or added unintended text")
	}
	for i, img := range r.Images {
		if img.Source != "turn" || img.Ordinal != int32(i+1) || img.MimeType != "image/png" || !bytes.Equal(img.Data, chatimages.PNG(t, i+1)) {
			t.Fatal("bound workflow lost current image bytes, provenance or order")
		}
	}
	var grants int64
	if err := db.Model(&attachment.Ref{}).Where("run_id=? AND task_id LIKE 'workflow:%' AND version_id='60' AND parent_ref_id IS NOT NULL", v.RunID).Count(&grants).Error; err != nil || grants != 2 {
		t.Fatalf("missing task-scoped grants: count=%d err=%v", grants, err)
	}
	in.RequestID = "revoked"
	in.Attachments = uploadImages(t, ctx, db, member, model.OriginPlaza)
	v, err = s.SubmitAgent(ctx, member, model.OriginPlaza, in)
	if err != nil {
		t.Fatal(err)
	}
	workflowSQL(t, db, "UPDATE core_provider_models SET configs=? WHERE id=41", []byte(`{"supports_vision":false}`))
	if ok, err := worker(s, "revoked").Once(ctx); !ok || !errors.Is(err, harness.ErrDenied) {
		t.Fatalf("expected revocation during execution: work=%v error=%v", ok, err)
	}
	if got := snapshot(t, s, member, v.RunID); got.Status != harness.Failed || got.ErrorCode != "access_denied" || len(calls) != 0 {
		t.Fatalf("revoked capability reached the model: status=%s calls=%d", got.Status, len(calls))
	}
	if err := db.Model(&attachment.Ref{}).Where("run_id=? AND task_id LIKE 'workflow:%'", v.RunID).Count(&grants).Error; err != nil || grants != 0 {
		t.Fatal("revoked workflow received image grants", err)
	}
}

func TestAgentBoundWorkflowDocuments(t *testing.T) {
	const graph = `{"workflow":{"graph":{"nodes":[
		{"id":"aabbccdd","slug":"start"},
		{"id":"cccccccc","slug":"llm","provider_config":{"provider_id":"40","model_id":"41"},
		 "user_prompt":"{{aabbccdd.text}}","receive_documents":true},
		{"id":"bbbbbbbb","slug":"output_message","inputs":{"data":[{"name":"output","value":"{{cccccccc.answer}}"}]}}
	],"edges":[]}}}`
	for _, tc := range []struct {
		name       string
		pre, photo bool
	}{
		{"documents-only", false, false},
		{"separate-cache-keys", true, false},
		{"mixed-same-binding", false, true},
		{"mixed-separate-bindings", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := chatimages.Context(t)
			db := database(t)
			prev := dbglobal.DB
			dbglobal.DB = db
			t.Cleanup(func() { dbglobal.DB = prev })
			probe := boundWorkflowRPC(t)
			calls := probe.calls
			c := workflowFixture(t, db)
			workflowSQL(t, db, "UPDATE core_providers SET provider_name='openai',secret_config=? WHERE id=40", []byte(`{"host":"https://gateway.invalid/v1","secret_key":"test-only"}`))
			version := graph
			if tc.photo {
				enableImages(t, db)
				version = strings.Replace(graph, `"receive_documents":true`, `"receive_documents":true,"vision":{"enable":true,"source":"turn.attachments"}`, 1)
			} else {
				workflowSQL(t, db, "UPDATE core_provider_models SET configs=? WHERE id=41", []byte(`{"supports_vision":false}`))
			}
			workflowSQL(t, db, "UPDATE core_app_versions SET snapshot=? WHERE id=60", version)
			manual := bindWorkflow("summarize", "direct", "60")
			manual.ForwardDocuments = true
			manual.ForwardImages = tc.photo && !tc.pre
			if tc.pre {
				// An otherwise identical request without document permission must
				// never supply the manual step's cached result.
				pre := bindWorkflow("lookup", "reference", "60")
				pre.ForwardImages = tc.photo
				c.Workflows.Pre = []cfg.WorkflowBinding{pre}
				manual.ReuseFrom, manual.SourceBindingID = pre.ID, pre.ID
			} else if !tc.photo {
				wrong := bindWorkflow("summarize", "direct", "61")
				wrong.ForwardDocuments = true
				c.Workflows.Manual = []cfg.WorkflowBinding{wrong}
				c = save(t, db, owner, c)
				if _, err := cfg.Publish(db, owner, c.Revision); !errors.Is(err, cfg.ErrInvalid) {
					t.Fatal("allowed forwarding to a version without document input", err)
				}
			}
			c.Workflows.Manual = []cfg.WorkflowBinding{manual, bindWorkflow("plain", "direct", "60")}
			publish(t, db, owner, save(t, db, owner, c))
			s := agentService(t, db, func(llm.Request) (llm.Turn, error) {
				t.Error("unexpected Agent model call in direct mode")
				return llm.Turn{}, nil
			})
			scope := attachments.Scope{WorkspaceID: member.WorkspaceID, AppID: member.AppID, ActorID: member.UserID, Origin: model.OriginPlaza}
			doc := func(body string) attachments.Input {
				t.Helper()
				v, err := attachments.UploadNamed(ctx, db, scope, "note.txt", []byte(body), "text/plain")
				if err != nil || v.Type != "file" {
					t.Fatal("uploading test document", err)
				}
				return attachments.Input{Type: v.Type, FileID: v.FileID}
			}
			const one, two = "local-note-A {{aabbccdd.text}}", "local-note-B"
			parts := attachments.Inputs{doc(one)}
			if tc.photo {
				parts = append(parts, uploadImages(t, ctx, db, member, model.OriginPlaza)[0])
			}
			parts = append(parts, doc(two))
			in := harness.Submission{RequestID: "ignored", Attachments: parts, Workflow: &cfg.WorkflowChoice{BindingID: "plain"}}
			if tc.pre && !tc.photo {
				in.Query = "same question"
			}
			if _, err := s.SubmitAgent(ctx, member, model.OriginPlaza, in); !errors.Is(err, cfg.ErrInvalid) {
				t.Fatal("an ungranted binding accepted documents", err)
			}
			count(t, db, &attachment.Ref{}, 0)
			in.RequestID, in.Workflow.BindingID = "read", manual.ID
			v, err := s.SubmitAgent(ctx, member, model.OriginPlaza, in)
			if err != nil {
				t.Fatal(err)
			}
			if tc.pre {
				imageSteps(t, ctx, s, 1)
				if len(calls) != 1 {
					t.Fatal("missing preprocessor request")
				}
				pre := <-calls
				if pre.UserPrompt != in.Query || (len(pre.Images) > 0) != tc.photo {
					t.Fatal("document leaked to preprocessor or image forwarding was lost")
				}
			}
			imageSteps(t, ctx, s, 1)
			out := snapshot(t, s, member, v.RunID)
			if out.Status != harness.Succeeded || len(calls) != 0 || len(probe.files) != 2 || out.Steps[len(out.Steps)-1].Workflow.Reused {
				t.Fatalf("file binding failed or used a stale receipt: %s %s, file rounds=%d", out.Status, out.ErrorCode, len(probe.files))
			}
			first, second := <-probe.files, <-probe.files
			r := first.GetModel()
			if strings.Contains(r.UserPrompt, one) || strings.Contains(r.UserPrompt, two) ||
				!strings.HasPrefix(r.UserPrompt, in.Query) || strings.Contains(r.SystemPrompt, one) || strings.Contains(r.UserPrompt, parts[0].FileID) ||
				len(second.History) != 1 || len(second.History[0].Results) != 2 ||
				!strings.Contains(second.History[0].Results[0], one) || !strings.Contains(second.History[0].Results[1], two) ||
				(len(r.Images) > 0) != manual.ForwardImages {
				t.Fatal("unexpected initial file contents, explicit results, order, or image permission")
			}
			if manual.ForwardImages && (len(r.Images) != 1 || r.Images[0].Ordinal != 2 || !bytes.Equal(r.Images[0].Data, chatimages.PNG(t, 1))) {
				t.Fatal("mixed attachments lost the image's original position")
			}

			var session model.AgentSession
			if err := db.Where("run_id=?", v.RunID).Take(&session).Error; err != nil || strings.Contains(session.State+session.Query+session.Answer, "local-note-") {
				t.Fatal("document contents persisted in the Agent session", err)
			}
		})
	}
}
