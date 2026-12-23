package external

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/external"
	"github.com/allotroper/floqex/api/app/services/harness"
	"github.com/gin-gonic/gin"
)

// Keep response ownership for the lifetime of the invocation. Start is called
// only after authorization and validation, and only for a streaming release.
type runStream struct {
	w            gin.ResponseWriter
	ctx          context.Context
	cancel       context.CancelFunc
	runID        string
	includeSteps *bool
	accept       streamOptions
	mu           sync.Mutex
	wg           sync.WaitGroup
}

func newRunStream(c *gin.Context) *runStream {
	c.Writer.Header().Add("Vary", "Accept")
	ctx, cancel := context.WithTimeout(c.Request.Context(), external.RunTimeout)
	return &runStream{w: c.Writer, ctx: ctx, cancel: cancel, accept: streamAccept(c.Request.Header)}
}

type streamOptions struct {
	requested bool
	steps     bool
}

// Approvals and result lookups default to JSON, including for */* clients.
func streamAccept(header http.Header) streamOptions {
	var opts streamOptions
	for _, line := range header.Values("Accept") {
		for item := range strings.SplitSeq(line, ",") {
			media, params, err := mime.ParseMediaType(strings.TrimSpace(item))
			if err != nil || media != "text/event-stream" {
				continue
			}
			if q, ok := params["q"]; ok {
				weight, err := strconv.ParseFloat(q, 64)
				if err != nil || !(weight > 0 && weight <= 1) {
					continue
				}
			}
			opts.requested = true
			if params["progress"] == "steps" {
				opts.steps = true
			}
		}
	}
	return opts
}

// A successful decision is committed before opening the reader. Closing the
// HTTP connection only stops this reader and cannot roll back the decision.
func resumeStream(c *gin.Context, p apikey.Principal, s *harness.Service, grant string) bool {
	stream := newRunStream(c)
	defer stream.close()
	if !stream.accept.requested {
		return false
	}
	v, err := s.ResumeAPIStream(stream.ctx, actor(c, p), c.Param("run_id"), grant, external.HarnessStream(stream))
	if c.Request.Context().Err() != nil {
		return true
	}
	if stream.runID == "" {
		if err != nil {
			runError(c, err)
			return true
		}
		return false
	}
	var answer external.Answer
	if err == nil {
		answer, err = external.HarnessAnswer(v)
	}
	stream.finish(answer, err)
	return true
}

func (s *runStream) Configure(includeSteps bool) {
	s.includeSteps = &includeSteps
}

func (s *runStream) Start(runID, conversationID string) error {
	s.runID = runID
	s.w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	s.w.Header().Set("X-Accel-Buffering", "no")
	data := harness.RunStarted{RunID: runID, ConversationID: conversationID, IncludeSteps: s.includeSteps}
	if err := s.event("run.started", data); err != nil {
		return err
	}
	s.wg.Go(func() {
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-tick.C:
				if s.write(": keep-alive\n\n") != nil {
					return
				}
			}
		}
	})
	return nil
}

func (s *runStream) close() {
	s.cancel()
	s.wg.Wait()
}

func (s *runStream) write(frame string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.w.WriteString(frame); err != nil {
		s.cancel()
		return err
	}
	s.w.Flush()
	return nil
}

func (s *runStream) event(kind string, data any) error {
	return s.Event(harness.RunEvent{RunID: s.runID, Type: kind, Data: data})
}

func (s *runStream) Event(event harness.RunEvent) error {
	if event.RunID != s.runID {
		return harness.ErrDenied
	}
	var payload any = event
	name := event.Type
	if s.includeSteps == nil {
		name = ""
		payload = gin.H{"type": event.Type, "data": event.Data}
	}
	frame, err := response.SSEFrame(name, payload)
	if err != nil {
		return err
	}
	return s.write(frame)
}

func (s *runStream) Delta(text string) error {
	return s.event("message.delta", gin.H{"text": text})
}

func (s *runStream) StepProgress() func(int) error {
	if !s.accept.steps {
		return nil
	}
	return func(completed int) error {
		return s.event("run.progress", gin.H{"run_id": s.runID, "completed_steps": completed})
	}
}

func (s *runStream) finish(answer external.Answer, err error) {
	s.close() // Stop heartbeats before writing the terminal frame.
	if err == nil && answer.Status == harness.WaitingApproval {
		_ = s.event("run.waiting_approval", answer)
		return
	}
	if err == nil {
		_ = s.event("run.completed", answer)
		return
	}
	if errors.Is(err, external.ErrRun) && answer.ErrorCode != "" && answer.RunID == s.runID {
		_ = s.event("run.failed", answer)
		return
	}
	code := "run_failed"
	if errors.Is(err, context.DeadlineExceeded) {
		code = "timeout"
	}
	_ = s.event("run.failed", gin.H{"run_id": s.runID, "status": "failed", "error_code": code})
}
