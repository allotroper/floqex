package external

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/allotroper/floqex/api/app/services/external"
	"github.com/gin-gonic/gin"
)

// Keep response ownership for the lifetime of the invocation. Start is called
// only after authorization and validation, and only for a streaming release.
type runStream struct {
	w      gin.ResponseWriter
	ctx    context.Context
	cancel context.CancelFunc
	runID  string
	mu     sync.Mutex
	wg     sync.WaitGroup
}

func (s *runStream) Start(runID, conversationID string) error {
	s.runID = runID
	s.w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	s.w.Header().Set("X-Accel-Buffering", "no")
	data := gin.H{"run_id": runID}
	if conversationID != "" {
		data["conversation_id"] = conversationID
	}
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
	b, err := json.Marshal(gin.H{"type": kind, "data": data})
	if err != nil {
		return err
	}
	return s.write("data: " + string(b) + "\n\n")
}

func (s *runStream) Delta(text string) error {
	return s.event("message.delta", gin.H{"text": text})
}

func (s *runStream) finish(answer external.Answer, err error) {
	s.close() // Stop heartbeats before writing the terminal frame.
	if err == nil {
		_ = s.event("run.completed", answer)
		return
	}
	code := "run_failed"
	if errors.Is(err, context.DeadlineExceeded) {
		code = "timeout"
	}
	_ = s.event("run.failed", gin.H{"run_id": s.runID, "status": "failed", "error_code": code})
}
