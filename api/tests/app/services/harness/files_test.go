package harness_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/app/services/mcp"
	rt "github.com/allotroper/floqex/api/app/services/toolruntime"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/allotroper/floqex/api/tests/internal/chatimages"
	"gorm.io/gorm"
)

type offeredFileRef struct {
	ID   string `json:"file_id"`
	Name string `json:"name"`
}

func offeredFile(t *testing.T, query, name string) string {
	t.Helper()
	// The manifest is compact JSON on its own line after the user text.
	// Only use the model-visible, scoped identifier from that manifest.
	for _, line := range strings.Split(query, "\n") {
		var rows []offeredFileRef
		if json.Unmarshal([]byte(line), &rows) == nil {
			for _, row := range rows {
				if row.Name == name && strings.HasPrefix(row.ID, "f_") {
					return row.ID
				}
			}
		}
	}
	t.Error("missing authorized file reference")
	return "f_000000000000000000000000"
}

func fileCall(id, name string, args map[string]any) llm.Call {
	raw, _ := json.Marshal(args)
	return llm.Call{ID: id, Name: name, Arguments: raw}
}

func TestAgentFileHistory(t *testing.T) {
	testAgentFileHistory(t, database(t))
}

func testAgentFileHistory(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := chatimages.Context(t)
	c := setupTeam(t, db)
	c.RootRole.ReceiveFiles = new(true)
	c.RootRole.AllowFileHistory = true
	publish(t, db, owner, save(t, db, owner, c))
	const marker = "transient-private-artifact"
	scope := attachments.Scope{WorkspaceID: member.WorkspaceID, AppID: member.AppID, ActorID: member.UserID, Origin: model.OriginPlaza}
	file, err := attachments.UploadNamed(ctx, db, scope, "scoped.txt", []byte(marker), "text/plain")
	if err != nil {
		t.Fatal(err)
	}
	stage, round := "initial", 0
	id := ""
	service := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		if strings.Contains(req.Query, marker) || strings.Contains(req.System, marker) {
			t.Error("file content appeared in initial user context")
		}
		switch stage {
		case "initial":
			if !slices.ContainsFunc(req.Tools, func(tool llm.Tool) bool { return tool.Name == "read_file" }) {
				t.Error("authorized role was not offered file tools")
			}
			offeredFile(t, req.Query, "scoped.txt")
			// A response without calls must leave the file body untouched.
			return llm.Turn{Text: "No file read."}, nil
		case "follow-up":
			round++
			switch round {
			case 1:
				if strings.Contains(req.Query, "scoped.txt") {
					t.Error("previous files appeared automatically")
				}
				return llm.Turn{Calls: []llm.Call{fileCall("list", "list_files", map[string]any{})}}, nil
			case 2:
				result := req.History[0].Results[0]
				var list []offeredFileRef
				if json.Unmarshal([]byte(result), &list) != nil || len(list) != 1 || list[0].Name != "scoped.txt" || list[0].ID == "" || strings.Contains(result, marker) {
					return llm.Turn{}, errors.New("historical file listing did not return metadata")
				}
				id = list[0].ID
				return llm.Turn{Calls: []llm.Call{fileCall("read", "read_file", map[string]any{"file_id": id})}}, nil
			default:
				last := req.History[len(req.History)-1].Results[0]
				if !strings.Contains(last, marker) {
					t.Error("historical file read did not return expected content")
				}
				return llm.Turn{Text: "History read."}, nil
			}
		case "another conversation":
			if slices.ContainsFunc(req.Tools, func(tool llm.Tool) bool { return tool.Name == "read_file" }) {
				t.Error("historical file tools offered in a conversation without files")
			}
			return llm.Turn{Calls: []llm.Call{fileCall("forged", "read_file", map[string]any{"file_id": id})}}, nil
		}
		return llm.Turn{}, errors.New("unexpected stage")
	})
	each := func(in harness.Submission, rounds int, failing bool) harness.RunView {
		t.Helper()
		view, err := service.SubmitAgent(ctx, member, model.OriginPlaza, in)
		if err != nil {
			t.Fatal(err)
		}
		for range rounds {
			worked, err := worker(service, "files-worker").Once(ctx)
			if !worked || (err != nil) != failing {
				t.Fatalf("file run %s, worked=%v err=%v", in.RequestID, worked, err)
			}
		}
		var session model.AgentSession
		if err := db.Where("run_id=?", view.RunID).Take(&session).Error; err != nil || strings.Contains(session.State, marker) {
			t.Fatal("file body persisted in task checkpoint", err)
		}
		return snapshot(t, service, member, view.RunID)
	}
	initial := each(harness.Submission{RequestID: "attached", Attachments: attachments.Inputs{{Type: file.Type, FileID: file.FileID}}}, 1, false)
	if initial.Status != harness.Succeeded || initial.Answer != "No file read." {
		t.Fatalf("unexpected initial run: %s %s", initial.Status, initial.ErrorCode)
	}
	stage = "follow-up"
	follow := each(harness.Submission{RequestID: "follow-up", ConversationID: initial.ConversationID, Query: "Read earlier file"}, 3, false)
	if follow.Status != harness.Succeeded || follow.Answer != "History read." {
		t.Fatalf("historical access failed: %s %s", follow.Status, follow.ErrorCode)
	}
	stage = "another conversation"
	denied := each(harness.Submission{RequestID: "separate", Query: "hello"}, 1, true)
	if denied.Status != harness.Failed || denied.ErrorCode != "invalid_action" {
		t.Fatalf("forged historical access accepted: %s %s", denied.Status, denied.ErrorCode)
	}
}

func TestAgentFileFlags(t *testing.T) {
	var config cfg.Config
	const raw = `{"root_role":{"receive_documents":true,"receive_files":false,"allow_file_history":true},"roles":[{"receive_documents":true}],"workflows":{"pre":[{"forward_documents":true,"forward_files":false},{"forward_documents":true}]}}`
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		t.Fatal(err)
	}
	if config.RootRole.ReceivesFiles() || !config.RootRole.AllowFileHistory || !config.Roles[0].ReceivesFiles() ||
		config.Workflows.Pre[0].ForwardsFiles() || !config.Workflows.Pre[1].ForwardsFiles() || !config.AcceptsFiles() {
		t.Fatal("new fields did not take precedence over legacy aliases")
	}
	config.Roles, config.Workflows = nil, cfg.WorkflowSet{}
	if config.AcceptsFiles() {
		t.Fatal("historical access advertised incoming file capability")
	}
}

func TestAgentFileIntake(t *testing.T) {
	for _, origin := range []string{model.OriginDebug, model.OriginAPI} {
		t.Run(origin, func(t *testing.T) {
			ctx := chatimages.Context(t)
			db := database(t)
			config := setupTeam(t, db)
			config.Async = origin == model.OriginAPI
			config.RootRole.ReceiveFiles = new(true)
			config.RootRole.AllowFileHistory = true
			config = save(t, db, owner, config)
			publish(t, db, owner, config)
			scope := owner
			if origin == model.OriginAPI {
				scope = newAPIKey(t, db)
			}
			const marker = "file-intake-content"
			file, err := attachments.UploadNamed(ctx, db, attachments.Scope{
				AppID: scope.AppID, WorkspaceID: scope.WorkspaceID, ActorID: scope.UserID, Origin: origin,
			}, "note.txt", []byte(marker), "text/plain")
			if err != nil {
				t.Fatal(err)
			}
			blockTools := false
			service := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
				if strings.Contains(req.Query, marker) || strings.Contains(req.System, marker) {
					t.Error("file body bypassed explicit tool access")
				}
				if blockTools {
					return llm.Turn{}, llm.ErrToolsUnsupported
				}
				if len(req.History) == 0 {
					id := offeredFile(t, req.Query, "note.txt")
					return llm.Turn{Calls: []llm.Call{fileCall("read", "read_file", map[string]any{"file_id": id})}}, nil
				}
				if len(req.History[0].Results) != 1 || !strings.Contains(req.History[0].Results[0], marker) {
					t.Error("the provider did not receive the explicit tool result")
				}
				return llm.Turn{Text: "file accepted"}, nil
			})
			input := attachments.Inputs{{Type: file.Type, FileID: file.FileID}}
			if origin == model.OriginDebug {
				view, err := service.SubmitAgent(ctx, scope, origin, harness.Submission{
					RequestID: "file-debug", DraftRevision: config.Revision, Attachments: input,
				})
				if err != nil {
					t.Fatal(err)
				}
				imageSteps(t, ctx, service, 2)
				end := snapshot(t, service, scope, view.RunID)
				if end.Status != harness.Succeeded || end.Answer != "file accepted" {
					t.Fatalf("debug file input failed: %s %s", end.Status, end.ErrorCode)
				}
				return
			}
			apiInput := harness.APIRequest{RequestID: "file-api", Attachments: input}
			if _, err := service.RunAPIChat(ctx, newAPIKey(t, db), apiInput, harness.APIStream{}); err == nil {
				t.Fatal("another API key obtained access to private file")
			}
			view, err := service.RunAPIChat(ctx, scope, apiInput, harness.APIStream{})
			if err != nil {
				t.Fatal(err)
			}
			imageSteps(t, ctx, service, 2)
			end, err := service.APIResult(ctx, scope, view.RunID)
			if err != nil || end.Status != harness.Succeeded || end.Answer != "file accepted" {
				t.Fatalf("API file input failed: %s %s %v", end.Status, end.ErrorCode, err)
			}
			apiInput.RequestID, apiInput.ConversationID = "unsupported", view.ConversationID
			blockTools = true
			view, err = service.RunAPIChat(ctx, scope, apiInput, harness.APIStream{})
			if err != nil {
				t.Fatal(err)
			}
			if worked, err := worker(service, "files-worker").Once(ctx); !worked || err == nil {
				t.Fatalf("unsupported model must fail the run: %v %v", worked, err)
			}
			end, err = service.APIResult(ctx, scope, view.RunID)
			if err != nil || end.Status != harness.Failed || end.ErrorCode != "file_tools_unsupported" {
				t.Fatalf("missing switch-model failure: %s %s %v", end.Status, end.ErrorCode, err)
			}
		})
	}
}

func TestAgentFileCallBudget(t *testing.T) {
	for _, test := range []struct {
		name  string
		steps int
		calls int
	}{{"file_window_limit", 64, 5}, {"configured_steps", 2, 1}} {
		t.Run(test.name, func(t *testing.T) {
			ctx := chatimages.Context(t)
			db := database(t)
			config := setupTeam(t, db)
			config.RootRole.ReceiveFiles = new(true)
			config.Limits.MaxSteps = test.steps
			publish(t, db, owner, save(t, db, owner, config))
			scope := attachments.Scope{WorkspaceID: member.WorkspaceID, AppID: member.AppID, ActorID: member.UserID, Origin: model.OriginPlaza}
			file, err := attachments.UploadNamed(ctx, db, scope, "budget.txt", []byte("private"), "text/plain")
			if err != nil {
				t.Fatal(err)
			}
			svc := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
				id := offeredFile(t, req.Query, "budget.txt")
				turn := llm.Turn{}
				for i := range test.calls {
					turn.Calls = append(turn.Calls, fileCall(fmt.Sprint("read-", i), "read_file", map[string]any{"file_id": id}))
				}
				return turn, nil
			})
			view, err := svc.SubmitAgent(ctx, member, model.OriginPlaza, harness.Submission{
				RequestID: "too-many-file-reads", Attachments: attachments.Inputs{{Type: file.Type, FileID: file.FileID}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if worked, err := worker(svc, "files-worker").Once(ctx); !worked || err == nil {
				t.Fatalf("expected a worker rejection, worked=%v err=%v", worked, err)
			}
			end := snapshot(t, svc, member, view.RunID)
			if end.Status != harness.Failed || end.ErrorCode != "budget_exceeded" || len(end.Steps) != 1 {
				t.Fatalf("over-budget model actions were accepted: %s %s", end.Status, end.ErrorCode)
			}
		})
	}
}

func TestAgentFileApprovalRecovery(t *testing.T) {
	testAgentFileApprovalRecovery(t, database(t))
}

func testAgentFileApprovalRecovery(t *testing.T, db *gorm.DB) {
	t.Helper()
	f := newTools(t, db)
	ctx := mcp.WithClient(chatimages.Context(t), f.remote)
	binding := f.bindings["save_draft"]
	config := f.config
	config.RootRole.ReceiveFiles = new(true)
	config.RootRole.AllowFileHistory = true
	config.RootRole.MCPBindings = []mcp.Binding{binding}
	publish(t, db, owner, save(t, db, owner, config))
	const marker = "file-approval-private-content"
	scope := attachments.Scope{WorkspaceID: member.WorkspaceID, AppID: member.AppID, ActorID: member.UserID, Origin: model.OriginPlaza}
	file, err := attachments.UploadNamed(ctx, db, scope, "approval.txt", []byte(marker), "text/plain")
	if err != nil {
		t.Fatal(err)
	}
	first := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		offeredFile(t, req.Query, "approval.txt")
		return llm.Turn{Text: "stored reference"}, nil
	})
	initial, err := first.SubmitAgent(ctx, member, model.OriginPlaza, harness.Submission{RequestID: "original", Attachments: attachments.Inputs{{Type: file.Type, FileID: file.FileID}}})
	if err != nil {
		t.Fatal(err)
	}
	imageSteps(t, ctx, first, 1)
	before := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		switch len(req.History) {
		case 0:
			return llm.Turn{Calls: []llm.Call{fileCall("list", "list_files", map[string]any{})}}, nil
		case 1:
			var rows []offeredFileRef
			if err := json.Unmarshal([]byte(req.History[0].Results[0]), &rows); err != nil || len(rows) != 1 {
				return llm.Turn{}, fmt.Errorf("missing historical file before approval: %v", err)
			}
			return llm.Turn{Calls: []llm.Call{fileCall("read", "read_file", map[string]any{"file_id": rows[0].ID})}}, nil
		default:
			if !strings.Contains(req.History[1].Results[0], marker) {
				t.Error("file not read before approval")
			}
			return llm.Turn{Calls: []llm.Call{call("write", rt.Alias(binding), `{"sku":"sku-1"}`)}}, nil
		}
	})
	next, err := before.SubmitAgent(ctx, member, model.OriginPlaza, harness.Submission{RequestID: "follow", Query: "resume", ConversationID: initial.ConversationID})
	if err != nil {
		t.Fatal(err)
	}
	imageSteps(t, ctx, before, 3)
	pending := snapshot(t, before, member, next.RunID)
	if pending.Status != harness.WaitingApproval || len(pending.Steps) != 4 || pending.Steps[3].ApprovalID == "" {
		t.Fatalf("expected a waiting approval, got %s %s", pending.Status, pending.ErrorCode)
	}
	var saved model.AgentSession
	if err := db.Where("run_id=?", next.RunID).Take(&saved).Error; err != nil || strings.Contains(saved.State, marker) {
		t.Fatal("file body persisted during approval", err)
	}
	now := db.NowFunc().UTC()
	workflowSQL(t, db, "UPDATE chat_attachments SET expires_at=?", now.Add(-time.Hour))
	t.Setenv("CHAT_IMAGES_ENABLED", "false")
	t.Setenv("APPENV_CHAT_IMAGES_ENABLED", "false")
	if err := attachments.Cleanup(ctx, db, 20); err != nil {
		t.Fatal(err)
	}
	after := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		if len(req.History) != 3 || !strings.Contains(req.History[1].Results[0], marker) {
			t.Error("pending model call lost pinned file after disabling attachments")
		}
		if slices.ContainsFunc(req.Tools, func(tool llm.Tool) bool { return tool.Name == "list_files" }) {
			t.Error("model could discover additional files while disabled")
		}
		return llm.Turn{Text: "resume complete"}, nil
	})
	if _, err := after.Decide(ctx, "10", "21", pending.Steps[3].ApprovalID, harness.Decision{CommandID: "ok", ExpectedRevision: 1, Decision: "approve"}); err != nil {
		t.Fatal(err)
	}
	imageSteps(t, ctx, after, 2)
	end := snapshot(t, after, member, next.RunID)
	if end.Status != harness.Succeeded || end.Answer != "resume complete" {
		t.Fatalf("approved run could not resume: %s %s", end.Status, end.ErrorCode)
	}
}
