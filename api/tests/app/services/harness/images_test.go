package harness_test

import (
	"bytes"
	"context"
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
	"github.com/allotroper/floqex/api/app/services/plaza"
	rt "github.com/allotroper/floqex/api/app/services/toolruntime"
	dbglobal "github.com/allotroper/floqex/api/library/database"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/allotroper/floqex/api/tests/internal/chatimages"
	"gorm.io/gorm"
)

func enableImages(t *testing.T, db *gorm.DB) {
	t.Helper()
	workflowSQL(t, db, "UPDATE core_providers SET provider_name='openai' WHERE id=40")
	workflowSQL(t, db, "UPDATE core_provider_models SET configs=? WHERE id=41", []byte(`{"supports_vision":true}`))
}
func uploadImages(t *testing.T, ctx context.Context, db *gorm.DB, scope model.Scope, origin string) attachments.Inputs {
	t.Helper()
	var inputs attachments.Inputs
	for i := 1; i <= 2; i++ {
		v, err := attachments.Upload(ctx, db, attachments.Scope{WorkspaceID: scope.WorkspaceID, ActorID: scope.UserID, AppID: scope.AppID, Origin: origin}, chatimages.PNG(t, i), "image/png")
		if err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, attachments.Input{Type: "image", FileID: v.FileID})
	}
	return inputs
}
func imageSteps(t *testing.T, ctx context.Context, s *harness.Service, n int) {
	t.Helper()
	for range n {
		if ok, err := worker(s, "image-worker").Once(ctx); err != nil || !ok {
			t.Fatalf("work=%v err=%v", ok, err)
		}
	}
}

func TestAgentImageRouting(t *testing.T) {
	ctx := chatimages.Context(t)
	db := database(t)
	c := team(setupTeam(t, db))
	c.Roles[0].ReceiveImages = true
	c = save(t, db, owner, c)
	if _, err := cfg.Publish(db, owner, c.Revision); !errors.Is(err, cfg.ErrInvalid) || !strings.Contains(err.Error(), "reviewer") {
		t.Fatal("inherited text model accepted", err)
	}
	enableImages(t, db)
	publish(t, db, owner, c)
	inputs := uploadImages(t, ctx, db, owner, model.OriginDebug)
	child := 0
	service := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		if req.System == "sub" {
			child++
			if len(req.Images) != 2 || !bytes.Equal(req.Images[0].Data, chatimages.PNG(t, 1)) || !bytes.Equal(req.Images[1].Data, chatimages.PNG(t, 2)) {
				t.Error("child image order")
			}
			return llm.Turn{Text: "result"}, nil
		}
		if len(req.Images) != 0 || strings.Contains(req.Query, inputs[0].FileID) {
			t.Error("ungranted text role saw an attachment")
		}
		if len(req.History) == 0 {
			return llm.Turn{Calls: []llm.Call{delegate("ask", "reviewer", "compare")}}, nil
		}
		return llm.Turn{Text: "done"}, nil
	})
	in := harness.Submission{DraftRevision: c.Revision, RequestID: "one", Attachments: inputs}
	first, err := service.SubmitAgent(ctx, owner, model.OriginDebug, in)
	if err != nil || len(first.Attachments) != 2 || first.Query != "" {
		t.Fatalf("image-only submission: %v", err)
	}
	duplicate, err := service.SubmitAgent(ctx, owner, model.OriginDebug, in)
	if err != nil || duplicate.RunID != first.RunID {
		t.Fatal("replay", err)
	}
	slices.Reverse(in.Attachments)
	if _, err := service.SubmitAgent(ctx, owner, model.OriginDebug, in); !errors.Is(err, harness.ErrConflict) {
		t.Fatal("changed order replay", err)
	}
	imageSteps(t, ctx, service, 3)
	if end := snapshot(t, service, owner, first.RunID); end.Status != harness.Succeeded || child != 1 {
		t.Fatal("unexpected terminal state", end.Status, end.ErrorCode)
	}
	in.RequestID = "no-images"
	in.Attachments = nil
	if _, err := service.SubmitAgent(ctx, owner, model.OriginDebug, in); !errors.Is(err, harness.ErrInvalid) {
		t.Fatal("empty accepted", err)
	}
	in.RequestID = "revoked"
	in.Attachments = uploadImages(t, ctx, db, owner, model.OriginDebug)
	workflowSQL(t, db, "UPDATE core_provider_models SET configs=? WHERE id=41", []byte("{}"))
	if _, err := service.SubmitAgent(ctx, owner, model.OriginDebug, in); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatal("revoked model accepted", err)
	}
}

func TestAgentImageHistory(t *testing.T) {
	testAgentImageHistory(t, database(t))
}

func testAgentImageHistory(t *testing.T, db *gorm.DB) {
	ctx := chatimages.Context(t)
	prev := dbglobal.DB
	dbglobal.DB = db
	t.Cleanup(func() { dbglobal.DB = prev })
	c := setupTeam(t, db)
	c.RootRole.ReceiveImages = true
	c.RootRole.AllowImageHistory = true
	enableImages(t, db)
	c = save(t, db, owner, c)
	publish(t, db, owner, c)
	inputs := uploadImages(t, ctx, db, member, model.OriginPlaza)
	round := 0
	service := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		round++
		switch round {
		case 1:
			if len(req.Images) != 2 || req.Query != "" || len(req.Tools) != 0 {
				t.Error("first turn must have two images and no prior context")
			}
			return llm.Turn{Text: "first"}, nil
		case 2:
			if len(req.Images) != 0 || len(req.Tools) == 0 || strings.Contains(req.System, inputs[1].FileID) {
				t.Error("initial request disclosed history")
			}
			var index []attachments.HistoryImage
			if i := strings.LastIndex(req.System, "\n"); i < 0 || json.Unmarshal([]byte(req.System[i+1:]), &index) != nil || len(index) != 2 || index[1].Ordinal != 2 {
				t.Error("missing history index")
				return llm.Turn{Text: "error"}, nil
			}
			return llm.Turn{Calls: []llm.Call{call("view", "view_image", fmt.Sprintf(`{"image_id":%q}`, index[1].ID))}}, nil
		case 3:
			if len(req.Images) != 1 || !bytes.Equal(req.Images[0].Data, chatimages.PNG(t, 2)) || !strings.HasPrefix(req.Images[0].Source, "history:") || len(req.History) != 1 {
				t.Error("expected second historical image alone")
			}
			return llm.Turn{Text: "second"}, nil
		default:
			if len(req.Images) > 0 {
				t.Error("selection crossed turn boundary")
			}
			return llm.Turn{Text: "third"}, nil
		}
	})
	v, err := service.SubmitAgent(ctx, member, model.OriginPlaza, harness.Submission{RequestID: "first", Attachments: inputs})
	if err != nil {
		t.Fatal(err)
	}
	imageSteps(t, ctx, service, 1)
	if got := snapshot(t, service, member, v.RunID); got.Status != harness.Succeeded {
		t.Fatal(got.ErrorCode)
	}
	conv, rows, _, err := plaza.GetPlazaConversationMessages("10", "30", v.ConversationID, member.UserID, "", 30)
	if err != nil || len(rows) != 2 || !bytes.Contains(rows[0].Attachments, []byte(inputs[1].FileID)) || conv.Inputs != nil && bytes.Contains(*conv.Inputs, []byte("file_id")) {
		t.Fatal("missing private message or reference persisted in defaults", err)
	}
	for i := 2; i <= 3; i++ {
		x, err := service.SubmitAgent(ctx, member, model.OriginPlaza, harness.Submission{RequestID: fmt.Sprint(i), ConversationID: v.ConversationID, Query: "second?"})
		if err != nil {
			t.Fatal(err)
		}
		imageSteps(t, ctx, service, 4-i)
		if got := snapshot(t, service, member, x.RunID); got.Status != harness.Succeeded {
			t.Fatal(got.ErrorCode)
		}
	}
	if round != 4 {
		t.Fatal("expected exactly four provider requests")
	}
}

func TestAgentAPIImages(t *testing.T) {
	ctx := chatimages.Context(t)
	db := database(t)
	c := setupTeam(t, db)
	c.Async = true
	c.RootRole.ReceiveImages = true
	c.RootRole.AllowImageHistory = true
	enableImages(t, db)
	publish(t, db, owner, save(t, db, owner, c))
	scope := newAPIKey(t, db)
	other := newAPIKey(t, db)
	input := harness.APIRequest{RequestID: "async-image", Attachments: uploadImages(t, ctx, db, scope, model.OriginAPI)}
	calls := 0
	service := agentService(t, db, func(r llm.Request) (llm.Turn, error) {
		calls++
		if len(r.Images) != 2 || !bytes.Equal(r.Images[1].Data, chatimages.PNG(t, 2)) || r.Query != "" {
			t.Error("expected two images and no text")
		}
		return llm.Turn{Text: "compared"}, nil
	})
	if _, err := service.RunAPIChat(ctx, other, input, harness.APIStream{}); err == nil {
		t.Fatal("another key admitted")
	}
	v, err := service.RunAPIChat(ctx, scope, input, harness.APIStream{})
	if err != nil || !v.Async || v.RunID == "" {
		t.Fatal("submission", err)
	}
	again, err := service.RunAPIChat(ctx, scope, input, harness.APIStream{})
	if err != nil || again.RunID != v.RunID {
		t.Fatal("replay", err)
	}
	imageSteps(t, ctx, service, 1)
	result, err := service.APIResult(ctx, scope, v.RunID)
	if err != nil || result.Status != harness.Succeeded || result.Answer != "compared" || calls != 1 {
		t.Fatal("result", err, result.Status, result.ErrorCode)
	}
	if _, err := service.APIResult(ctx, other, v.RunID); err == nil {
		t.Error("another key read this run")
	}
	follow := harness.APIRequest{RequestID: "follow", Query: "再看第二张", ConversationID: v.ConversationID}
	if _, err := service.RunAPIChat(ctx, other, follow, harness.APIStream{}); !errors.Is(err, harness.ErrDenied) {
		t.Fatal("another key read a conversation", err)
	}
	resume := agentService(t, db, func(r llm.Request) (llm.Turn, error) {
		if len(r.History) == 0 {
			var items []attachments.HistoryImage
			if len(r.Images) != 0 || json.Unmarshal([]byte(r.System[strings.LastIndex(r.System, "\n")+1:]), &items) != nil || len(items) != 2 {
				t.Fatal("expected API conversation's metadata only")
			}
			return llm.Turn{Calls: []llm.Call{call("view", "view_image", fmt.Sprintf(`{"image_id":%q}`, items[1].ID))}}, nil
		}
		if len(r.Images) != 1 || !bytes.Equal(r.Images[0].Data, chatimages.PNG(t, 2)) {
			t.Fatal("wrong historical API image")
		}
		return llm.Turn{Text: "second"}, nil
	})
	f, err := resume.RunAPIChat(ctx, scope, follow, harness.APIStream{})
	if err != nil {
		t.Fatal(err)
	}
	imageSteps(t, ctx, resume, 2)
	if result, err := resume.APIResult(ctx, scope, f.RunID); err != nil || result.Answer != "second" || result.Status != harness.Succeeded {
		t.Fatal("follow up failed", err, result.Status, result.ErrorCode)
	}
}

// An accepted run may finish after expiry or disabling new uploads. Recreate
// the service so the continuation has only the persisted selection to go on.
func TestImageApprovalRecovery(t *testing.T) {
	db := database(t)
	f := newTools(t, db)
	ctx := mcp.WithClient(chatimages.Context(t), f.remote)
	b := f.bindings["save_draft"]
	c := f.config
	c.RootRole.ReceiveImages = true
	c.RootRole.AllowImageHistory = true
	c.RootRole.MCPBindings = []mcp.Binding{b}
	enableImages(t, db)
	publish(t, db, owner, save(t, db, owner, c))
	input := uploadImages(t, ctx, db, member, model.OriginPlaza)
	first := agentService(t, db, func(r llm.Request) (llm.Turn, error) {
		if len(r.Images) != 2 {
			t.Error("initial images missing")
		}
		return llm.Turn{Text: "ok"}, nil
	})
	v, err := first.SubmitAgent(ctx, member, model.OriginPlaza, harness.Submission{RequestID: "first", Attachments: input})
	if err != nil {
		t.Fatal(err)
	}
	imageSteps(t, ctx, first, 1)
	before := agentService(t, db, func(r llm.Request) (llm.Turn, error) {
		if len(r.History) == 0 {
			var items []attachments.HistoryImage
			if len(r.Images) != 0 || json.Unmarshal([]byte(r.System[strings.LastIndex(r.System, "\n")+1:]), &items) != nil || len(items) != 2 {
				t.Fatal("expected metadata only")
			}
			return llm.Turn{Calls: []llm.Call{call("look", "view_image", fmt.Sprintf(`{"image_id":%q}`, items[1].ID))}}, nil
		}
		if len(r.Images) != 1 || !bytes.Equal(r.Images[0].Data, chatimages.PNG(t, 2)) {
			t.Fatal("wrong selection")
		}
		return llm.Turn{Calls: []llm.Call{call("save", rt.Alias(b), `{"sku":"sku-1"}`)}}, nil
	})
	next, err := before.SubmitAgent(ctx, member, model.OriginPlaza, harness.Submission{RequestID: "next", Query: "第二张", ConversationID: v.ConversationID})
	if err != nil {
		t.Fatal(err)
	}
	imageSteps(t, ctx, before, 2)
	pending := snapshot(t, before, member, next.RunID)
	if pending.Status != harness.WaitingApproval || len(pending.Steps) != 3 || pending.Steps[2].ApprovalID == "" {
		t.Fatal("not waiting", pending.Status, pending.ErrorCode)
	}
	now := db.NowFunc().UTC()
	cleanupDB := db.Session(&gorm.Session{NowFunc: func() time.Time { return now }})
	workflowSQL(t, db, "UPDATE chat_attachments SET expires_at=?", now.Add(-time.Hour))
	t.Setenv("CHAT_IMAGES_ENABLED", "false")
	if err := attachments.Cleanup(ctx, cleanupDB, 20); err != nil {
		t.Fatal(err)
	}
	var kept []string
	if err := db.Table("chat_attachments").Where("deleted_at IS NULL").Pluck("file_id", &kept).Error; err != nil || !slices.Equal(kept, []string{input[1].FileID}) {
		t.Fatal("only the selected image should be protected", len(kept), err)
	}
	after := agentService(t, db, func(r llm.Request) (llm.Turn, error) {
		if len(r.History) != 2 || len(r.Images) != 1 || !bytes.Equal(r.Images[0].Data, chatimages.PNG(t, 2)) {
			t.Error("wrong selected image on recovery")
		}
		return llm.Turn{Text: "done"}, nil
	})
	if _, err = after.Decide(ctx, "10", "21", pending.Steps[2].ApprovalID, harness.Decision{CommandID: "ok", ExpectedRevision: 1, Decision: "approve"}); err != nil {
		t.Fatal(err)
	}
	imageSteps(t, ctx, after, 2)
	if end := snapshot(t, after, member, next.RunID); end.Status != harness.Succeeded {
		t.Fatal("failed to resume", end.Status, end.ErrorCode)
	}
	now = now.Add(2 * time.Minute) // Let the busy-file retry deadline elapse.
	if err := attachments.Cleanup(ctx, cleanupDB, 20); err != nil {
		t.Fatal(err)
	}
	var left int64
	if err := db.Table("chat_attachments").Where("deleted_at IS NULL").Count(&left).Error; err != nil || left != 0 {
		t.Fatal("unreleased images", left, err)
	}
}

func TestAgentPlazaDocuments(t *testing.T) {
	testAgentPlazaDocuments(t, database(t))
}

func testAgentPlazaDocuments(t *testing.T, db *gorm.DB) {
	ctx := chatimages.Context(t)
	prev := dbglobal.DB
	dbglobal.DB = db
	t.Cleanup(func() { dbglobal.DB = prev })
	c := team(setupTeam(t, db))
	c = save(t, db, owner, c)
	publish(t, db, owner, c)
	const marker = "doc-only-marker {{root.query}}"
	file, err := attachments.UploadNamed(ctx, db, attachments.Scope{WorkspaceID: member.WorkspaceID, AppID: member.AppID, ActorID: member.UserID, Origin: model.OriginPlaza}, "example.txt", []byte(marker), "text/plain")
	if err != nil {
		t.Fatal(err)
	}
	doc := attachments.Input{Type: file.Type, FileID: file.FileID}
	turn, child, reads := 1, 0, 0
	service := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		history, _ := json.Marshal(req.History)
		if strings.Contains(req.System, marker) || strings.Contains(req.Query, marker) || strings.Contains(req.Query, file.FileID) {
			t.Error("document contents appeared before an explicit file tool call")
		}
		if req.System == "sub" {
			if len(req.History) == 0 {
				child++
				if bytes.Contains(history, []byte(marker)) || len(req.Images) != 0 ||
					slices.ContainsFunc(req.Tools, func(tool llm.Tool) bool { return tool.Name == "read_file" }) != (turn != 2) {
					t.Error("child received the wrong attachment permissions")
				}
				if turn != 2 {
					id := offeredFile(t, req.Query, "example.txt")
					return llm.Turn{Calls: []llm.Call{fileCall("read", "read_file", map[string]any{"file_id": id})}}, nil
				}
			} else {
				reads++
				if turn == 2 || len(req.History[0].Results) != 1 || !strings.Contains(req.History[0].Results[0], marker) {
					t.Error("explicit file call did not return the original content")
				}
			}
			return llm.Turn{Text: "result"}, nil
		}
		if strings.Contains(req.Query, "example.txt") || req.Query == "" || bytes.Contains(history, []byte(marker)) ||
			len(req.Images) > 0 != (turn == 3) || slices.ContainsFunc(req.Tools, func(tool llm.Tool) bool { return tool.Name == "read_file" }) {
			t.Error("ungranted supervisor received attachment data or tools")
		}
		if len(req.History) == 0 {
			return llm.Turn{Calls: []llm.Call{delegate("ask", "reviewer", "review")}}, nil
		}
		return llm.Turn{Text: "done"}, nil
	})
	in := harness.Submission{RequestID: "denied", Attachments: attachments.Inputs{doc}}
	if _, err = service.SubmitAgent(ctx, member, model.OriginPlaza, in); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatal("unconfigured role accepted document", err)
	}
	c.Roles[0].ReceiveDocuments = true
	c = save(t, db, owner, c)
	publish(t, db, owner, c)
	in.RequestID = "document"
	first, err := service.SubmitAgent(ctx, member, model.OriginPlaza, in)
	if err != nil || first.Query != "" || len(first.Attachments) != 1 || first.Attachments[0].Name != "example.txt" {
		t.Fatal("document-only message", err)
	}
	again, err := service.SubmitAgent(ctx, member, model.OriginPlaza, in)
	if err != nil || again.RunID != first.RunID {
		t.Fatal("replay", err)
	}
	// A queued v5 checkpoint used CurrentDocuments. Resume it without
	// copying those documents into the model request before a tool call.
	var queued model.AgentSession
	var checkpoint map[string]json.RawMessage
	if err := db.Where("run_id=?", first.RunID).Take(&queued).Error; err != nil || json.Unmarshal([]byte(queued.State), &checkpoint) != nil {
		t.Fatal("missing queued checkpoint", err)
	}
	checkpoint["Schema"], checkpoint["CurrentDocuments"] = json.RawMessage("5"), checkpoint["CurrentFiles"]
	delete(checkpoint, "CurrentFiles")
	legacy, err := json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.AgentSession{}).Where("run_id=?", first.RunID).Update("state", string(legacy)).Error; err != nil {
		t.Fatal(err)
	}
	finish := func(id string) {
		t.Helper()
		rounds, wantRead := 4, turn
		if turn == 2 {
			rounds = 3
		}
		if turn >= 2 {
			wantRead--
		}
		imageSteps(t, ctx, service, rounds)
		if end := snapshot(t, service, member, id); end.Status != harness.Succeeded || child != turn || reads != wantRead {
			t.Fatal("unexpected terminal state", end.Status, end.ErrorCode, child, turn)
		}
		var session model.AgentSession
		if err := db.Where("run_id=?", id).Take(&session).Error; err != nil || strings.Contains(session.State, marker) || strings.Contains(session.Query, marker) {
			t.Fatal("document stored in session", err)
		}
	}
	finish(first.RunID)
	conv, rows, _, err := plaza.GetPlazaConversationMessages("10", "30", first.ConversationID, member.UserID, "", 30)
	if err != nil || len(rows) != 2 || !bytes.Contains(rows[0].Attachments, []byte("example.txt")) || bytes.Contains(rows[0].Attachments, []byte(marker)) || conv.Inputs != nil && bytes.Contains(*conv.Inputs, []byte("file_id")) || conv.Title != "文件对话（1 个）" {
		t.Fatal("incorrect document conversation", err)
	}
	turn = 2
	next, err := service.SubmitAgent(ctx, member, model.OriginPlaza, harness.Submission{RequestID: "next", ConversationID: first.ConversationID, Query: "again"})
	if err != nil {
		t.Fatal(err)
	}
	finish(next.RunID)
	turn = 3
	enableImages(t, db)
	c.RootRole.ReceiveImages = true
	publish(t, db, owner, save(t, db, owner, c))
	mixed, err := service.SubmitAgent(ctx, member, model.OriginPlaza, harness.Submission{RequestID: "mixed", ConversationID: first.ConversationID, Attachments: attachments.Inputs{doc, uploadImages(t, ctx, db, member, model.OriginPlaza)[0]}})
	if err != nil {
		t.Fatal(err)
	}
	finish(mixed.RunID)
}
