package harness_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	httpagent "github.com/allotroper/floqex/api/app/http/controllers/api/v1/agent"
	model "github.com/allotroper/floqex/api/app/models/harness"
	msg "github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	"github.com/allotroper/floqex/api/app/services/harness"
	dbglobal "github.com/allotroper/floqex/api/library/database"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func streamEndpoint(t *testing.T, db *gorm.DB, id string) func(string) *http.Response {
	t.Helper()
	prior := dbglobal.DB
	dbglobal.DB = db
	t.Cleanup(func() { dbglobal.DB = prior })
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("current_user_id", c.GetHeader("owner")) })
	r.POST("/:workspace_id/apps/:app_id/runs/:run_id/events", httpagent.Events)
	server := httptest.NewServer(r)
	t.Cleanup(server.Close)
	return func(user string) *http.Response {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
		t.Cleanup(cancel)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/10/apps/30/runs/"+id+"/events", strings.NewReader(`{"stream":true}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("owner", user)
		req.Header.Set("Content-Type", "application/json")
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { response.Body.Close() })
		return response
	}
}

func nextFrame(t *testing.T, scanner *bufio.Scanner, id, kind string, dst any) {
	t.Helper()
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var frame struct {
			ID   string          `json:"run_id"`
			Type string          `json:"type"`
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal([]byte(line[6:]), &frame) != nil || frame.ID != id || frame.Type != kind {
			t.Fatalf("unexpected frame: %s", frame.Type)
		}
		for _, forbidden := range []string{"private prompt", "internal-only", "arguments", "encrypted_reasoning", "signature", "<think>"} {
			if strings.Contains(line, forbidden) {
				t.Fatalf("leaked %s in stream", forbidden)
			}
		}
		if err := json.Unmarshal(frame.Data, dst); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatalf("stream closed before %s: %v", kind, scanner.Err())
}

func startTurn(t *testing.T, s *harness.Service) <-chan error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	done := make(chan error, 1)
	go func() {
		defer close(done)
		_, err := worker(s, "stream").Once(ctx)
		done <- err
	}()
	t.Cleanup(func() { cancel(); <-done })
	return done
}

func TestAgentPublicStream(t *testing.T) {
	db := database(t)
	publish(t, db, owner, save(t, db, owner, team(setupTeam(t, db))))
	resume := make(chan struct{})
	s, err := harness.NewStreamingAgentService(db, func(ctx context.Context, _ *gorm.DB, req llm.Request, emit, thinking func(string) error) (llm.Turn, error) {
		if req.System != "sub" && len(req.History) == 0 {
			if err := thinking("分配核实任务"); err != nil {
				return llm.Turn{}, err
			}
			call := delegate("job", "reviewer", "请核实交付时间")
			call.Signature = "internal-only"
			return llm.Turn{Text: "交给评审员核实", Calls: []llm.Call{call}, EncryptedReasoning: []string{"internal-only"}}, nil
		}
		if err := thinking("正在核对"); err != nil {
			return llm.Turn{}, err
		}
		first, rest := "预计", "周五完成"
		if req.System != "sub" {
			first, rest = "答复", "已确认"
		}
		const hidden = "<THINKING><think>internal-only</think>internal-only</THINKING><analysis>internal-only</analysis>"
		for _, chunk := range []string{hidden[:4], hidden[4:], first} {
			if err := emit(chunk); err != nil {
				return llm.Turn{}, err
			}
		}
		select {
		case <-ctx.Done():
			return llm.Turn{}, ctx.Err()
		case <-resume:
		}
		if err := emit(rest); err != nil {
			return llm.Turn{}, err
		}
		return llm.Turn{Text: hidden + first + rest}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.SubmitAgent(t.Context(), member, model.OriginPlaza, harness.Submission{RequestID: "live", Query: "交付时间？"})
	if err != nil {
		t.Fatal(err)
	}
	connect := streamEndpoint(t, db, v.RunID)
	if got := connect(owner.UserID); got.StatusCode != 404 {
		t.Fatalf("creator read another user's private run: %d", got.StatusCode)
	}
	runStep(t, worker(s, "parent"))
	for i, first := range []string{"预计", "答复"} {
		// Claim the turn before connecting. The server must return visible text
		// before the model is allowed to finish. A replay after completion cannot pass.
		done := startTurn(t, s)
		resp := connect(member.UserID)
		if resp.StatusCode != 200 || resp.Header.Get("X-Accel-Buffering") != "no" || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
			t.Fatal("missing live SSE headers")
		}
		scanner := bufio.NewScanner(resp.Body)
		var frame harness.RunView
		nextFrame(t, scanner, v.RunID, "run.snapshot", &frame)
		if frame.Status == harness.Queued {
			frame = harness.RunView{}
			nextFrame(t, scanner, v.RunID, "run.snapshot", &frame)
		}
		if frame.Status != harness.Running || len(frame.Steps) != i+2 || frame.Steps[1].Assignment != "请核实交付时间" || frame.Steps[1].ParentID != "root" || frame.Steps[0].Text != "交给评审员核实" {
			t.Fatal("missing assignment or incorrect speaker")
		}
		if frame.Steps[0].Thinking != "分配核实任务" {
			t.Fatal("tool round lost provider progress")
		}
		if frame.Steps[i+1].Thinking == "" {
			var delta harness.StepDelta
			nextFrame(t, scanner, v.RunID, "step.thinking", &delta)
			if delta.Position != i+1 || delta.Text != "正在核对" {
				t.Fatal("thinking delta sent to the wrong step")
			}
		}
		if frame.Steps[i+1].Text == "" {
			var delta harness.StepDelta
			nextFrame(t, scanner, v.RunID, "step.delta", &delta)
			if delta.Position != i+1 || delta.Text != first {
				t.Fatalf("bad live delta: %+v", delta)
			}
		} else if frame.Steps[i+1].Text != first {
			t.Fatal("unexpected partial snapshot")
		}
		resp.Body.Close()
		reconnected := connect(member.UserID)
		var latest harness.RunView
		again := bufio.NewScanner(reconnected.Body)
		nextFrame(t, again, v.RunID, "run.snapshot", &latest)
		if latest.Answer != "" || latest.Revision != frame.Revision || latest.Steps[i+1].Text != first || latest.Steps[i+1].Thinking != "正在核对" {
			t.Fatal("reconnect lost preview, advanced command revision or finalized a partial result")
		}
		count(t, db, &msg.PlazaChatMessage{}, 1)
		count(t, db, &model.Checkpoint{}, int64(i+1))
		select {
		case resume <- struct{}{}:
		case err := <-done:
			t.Fatalf("disconnected reader stopped generation: %v", err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			var final harness.RunView
			nextFrame(t, again, v.RunID, "run.snapshot", &final)
			if final.Status != harness.Succeeded || final.Answer != "答复已确认" || final.Steps[1].Text != "预计周五完成" || final.Steps[2].Text != final.Answer {
				t.Fatal("missing final transcript")
			}
		}
		reconnected.Body.Close()
	}
	var rows []msg.PlazaChatMessage
	if err := db.Order("id").Find(&rows).Error; err != nil || len(rows) != 2 || rows[1].Content != "答复已确认" {
		t.Fatal("only one user message and the successful answer belong in history", err)
	}
	for _, row := range rows {
		if row.RunID == nil || *row.RunID != v.RunID || row.ConversationId != v.ConversationID {
			t.Fatal("missing message-to-run association")
		}
	}
}

func TestAgentStreamFencing(t *testing.T) {
	for _, action := range []string{"pause", "cancel", "error", "revoked"} {
		t.Run(action, func(t *testing.T) {
			db := database(t)
			c := save(t, db, owner, setupTeam(t, db))
			release := make(chan struct{})
			s, err := harness.NewStreamingAgentService(db, func(ctx context.Context, _ *gorm.DB, _ llm.Request, emit, thinking func(string) error) (llm.Turn, error) {
				if err := thinking("进行中"); err != nil {
					return llm.Turn{}, err
				}
				if err := emit("部分正文<thi"); err != nil {
					return llm.Turn{}, err
				}
				select {
				case <-ctx.Done():
					return llm.Turn{}, ctx.Err()
				case <-release:
				}
				if action == "error" {
					return llm.Turn{}, errors.New("interrupted")
				}
				return llm.Turn{Text: "部分正文<thi"}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			v := debug(t, s, c)
			done := startTurn(t, s)
			deadline := time.Now().Add(4 * time.Second)
			for time.Now().Before(deadline) {
				v = snapshot(t, s, owner, v.RunID)
				if v.Steps[0].Text != "" {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if v.Answer != "" || v.Steps[0].Text != "部分正文" || v.Steps[0].Thinking != "进行中" {
				t.Fatal("preview leaked a partial thinking tag or was not streamed")
			}
			if action == "revoked" {
				if err := db.Exec("DELETE FROM workspace_has_users WHERE user_id=20").Error; err != nil {
					t.Fatal(err)
				}
				if rows, _, err := s.Preview(t.Context(), owner, v); !errors.Is(err, harness.ErrDenied) || len(rows) > 0 {
					t.Fatal("stream remained readable after revocation")
				}
			} else if action != "error" {
				if _, err := s.Control(t.Context(), owner, v.RunID, harness.Command{CommandID: action, ExpectedRevision: v.Revision, Action: action}); err != nil {
					t.Fatal(err)
				}
			}
			close(release)
			if err := <-done; err == nil {
				t.Fatal("accepted an interrupted result")
			}
			count(t, db, &model.Checkpoint{}, 0)
			if action == "revoked" {
				return
			}
			current := snapshot(t, s, owner, v.RunID)
			if current.Answer != "" || current.Steps[0].Text != "" || current.Steps[0].Thinking != "" {
				t.Fatal("interrupted output still visible")
			}
			if action == "pause" {
				if _, err := s.Control(t.Context(), owner, v.RunID, harness.Command{CommandID: "resume", ExpectedRevision: current.Revision, Action: "resume"}); err != nil {
					t.Fatal(err)
				}
				replacement := agentService(t, db, func(llm.Request) (llm.Turn, error) { return llm.Turn{Text: "重试成功"}, nil })
				runStep(t, worker(replacement, "replacement"))
				final := snapshot(t, s, owner, v.RunID)
				if final.Answer != "重试成功" || final.Steps[0].Text != final.Answer || final.Steps[0].Thinking != "" {
					t.Fatal("stale attempt contaminated the resumed turn")
				}
			}
		})
	}
}

// The provider cannot start the answer until both incremental progress events
// have reached the authorized client. Reconnecting must restore both channels.
func TestAgentThinkingStream(t *testing.T) {
	db := database(t)
	publish(t, db, owner, save(t, db, owner, setupTeam(t, db)))
	ready := make(chan struct{})
	advance := make(chan struct{})
	s, err := harness.NewStreamingAgentService(db, func(ctx context.Context, _ *gorm.DB, req llm.Request, emit, thinking func(string) error) (llm.Turn, error) {
		close(ready)
		for i, part := range []string{"正在整理", "公开资料", "完成", ""} {
			select {
			case <-ctx.Done():
				return llm.Turn{}, ctx.Err()
			case <-advance:
			}
			if i < 2 {
				if err := thinking(part); err != nil {
					return llm.Turn{}, err
				}
			} else if part != "" {
				if err := emit(part); err != nil {
					return llm.Turn{}, err
				}
			}
		}
		return llm.Turn{Text: "完成"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.SubmitAgent(t.Context(), member, model.OriginPlaza, harness.Submission{RequestID: "thinking", Query: "整理"})
	if err != nil {
		t.Fatal(err)
	}
	connect := streamEndpoint(t, db, v.RunID)
	done := startTurn(t, s)
	select {
	case <-ready:
	case err := <-done:
		t.Fatal("generator did not start", err)
	}
	next := func() {
		t.Helper()
		select {
		case advance <- struct{}{}:
		case err := <-done:
			t.Fatal("provider returned early", err)
		}
	}
	resp := connect(member.UserID)
	scanner := bufio.NewScanner(resp.Body)
	var initial harness.RunView
	nextFrame(t, scanner, v.RunID, "run.snapshot", &initial)
	if initial.Status != harness.Running || initial.Steps[0].Thinking != "" {
		t.Fatal("invalid initial state")
	}
	for _, part := range []string{"正在整理", "公开资料"} {
		next()
		var delta harness.StepDelta
		nextFrame(t, scanner, v.RunID, "step.thinking", &delta)
		if delta.Position != 0 || delta.Text != part {
			t.Fatal("expected an isolated provider progress delta")
		}
	}
	resp.Body.Close()
	again := connect(member.UserID)
	scanner = bufio.NewScanner(again.Body)
	var resumed harness.RunView
	nextFrame(t, scanner, v.RunID, "run.snapshot", &resumed)
	if resumed.Revision != initial.Revision || resumed.Steps[0].Thinking != "正在整理公开资料" || resumed.Steps[0].Text != "" || resumed.Answer != "" {
		t.Fatal("progress leaked into answer or did not survive reconnect")
	}
	count(t, db, &msg.PlazaChatMessage{}, 1)
	count(t, db, &model.Checkpoint{}, 0)
	next()
	var delta harness.StepDelta
	nextFrame(t, scanner, v.RunID, "step.delta", &delta)
	if delta.Text != "完成" {
		t.Fatal("progress contaminated the answer")
	}
	next()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var final harness.RunView
	nextFrame(t, scanner, v.RunID, "run.snapshot", &final)
	if final.Status != harness.Succeeded || final.Steps[0].Thinking != "正在整理公开资料" || final.Answer != "完成" || final.Steps[0].Text != "完成" {
		t.Fatal("missing final progress or incorrect answer")
	}
	var assistant msg.PlazaChatMessage
	if err := db.Where("run_id=? AND role=?", v.RunID, msg.RoleAssistant).Take(&assistant).Error; err != nil || assistant.Content != "完成" {
		t.Fatal("progress became chat history", err)
	}
	var session model.AgentSession
	var receipt model.Operation
	if err := db.Where("run_id=?", v.RunID).Take(&session).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Take(&receipt).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(session.State, "正在整理") || strings.Contains(receipt.Receipt, "正在整理") {
		t.Fatal("provider progress was written into the model history or a receipt")
	}
}
