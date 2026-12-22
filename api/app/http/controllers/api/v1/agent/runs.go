package agent

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/allotroper/floqex/api/app/http/response"
	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/gin-gonic/gin"
)

func scope(c *gin.Context) model.Scope {
	return model.Scope{WorkspaceID: c.Param("workspace_id"), AppID: c.Param("app_id"), UserID: auth.CurrentUID(c)}
}

func read(c *gin.Context, dst any) bool {
	d := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10))
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		failure(c, harness.ErrInvalid)
		return false
	}
	return true
}

func failure(c *gin.Context, err error) {
	switch {
	case errors.Is(err, harness.ErrDenied), errors.Is(err, cfg.ErrDenied), errors.Is(err, cfg.ErrNotPublished):
		response.Abort404(c, "智能体或任务不存在，或你没有访问权限")
	case errors.Is(err, harness.ErrConflict), errors.Is(err, cfg.ErrConflict):
		c.AbortWithStatusJSON(http.StatusConflict, gin.H{"status": 1, "message": "任务、草稿或会话状态已变化，请刷新后重试"})
	case errors.Is(err, harness.ErrPersonalSkill):
		c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{"status": 1, "message": harness.ErrPersonalSkill.Error()})
	case errors.Is(err, cfg.ErrSkillDependency):
		c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{"status": 1, "message": cfg.ErrSkillDependency.Error()})
	case errors.Is(err, cfg.ErrModelUnavailable):
		c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{"status": 1, "message": "请选择当前工作空间内可用的语言模型"})
	case errors.Is(err, harness.ErrInvalid), errors.Is(err, cfg.ErrInvalid):
		c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{"status": 1, "message": "请检查任务参数和智能体配置"})
	default:
		response.Abort500(c, "处理智能体任务失败")
	}
}
func service(c *gin.Context) *harness.Service {
	s, err := harness.NewAgentService(database.DB, nil)
	if err != nil {
		failure(c, err)
	}
	return s
}
func send(c *gin.Context, v harness.RunView, err error) {
	if err != nil {
		failure(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Data(c, v)
}

func Submit(origin string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input harness.Submission
		if !read(c, &input) {
			return
		}
		s := service(c)
		if s == nil {
			return
		}
		v, err := s.SubmitAgent(c.Request.Context(), scope(c), origin, input)
		if origin == model.OriginDebug && errors.Is(err, cfg.ErrUnconnected) {
			response.Error(c, err)
			return
		}
		send(c, v, err)
	}
}

func Snapshot(c *gin.Context) {
	s := service(c)
	if s == nil {
		return
	}
	v, err := s.Snapshot(c.Request.Context(), scope(c), c.Param("run_id"))
	send(c, v, err)
}

func Control(c *gin.Context) {
	var cmd harness.Command
	if !read(c, &cmd) {
		return
	}
	s := service(c)
	if s == nil {
		return
	}
	v, err := s.Control(c.Request.Context(), scope(c), c.Param("run_id"), cmd)
	send(c, v, err)
}

// A short authenticated SSE window allows re-authentication between windows.
// Disconnect only ends this reader, never the task or other subscriptions.
func Events(c *gin.Context) {
	var input struct {
		After  int64 `json:"after_seq"`
		Stream bool  `json:"stream"`
	}
	if !read(c, &input) {
		return
	}
	s := service(c)
	if s == nil {
		return
	}
	ctx, owner, id := c.Request.Context(), scope(c), c.Param("run_id")
	v, err := s.Snapshot(ctx, owner, id)
	if err != nil {
		failure(c, err)
		return
	}
	if input.After < 0 || input.After > v.LastSeq {
		failure(c, harness.ErrInvalid)
		return
	}
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-store")
	c.Header("X-Accel-Buffering", "no")
	c.Writer.Flush()
	if input.Stream {
		streamRun(c, s, owner, v)
		return
	}
	tick := time.NewTicker(750 * time.Millisecond)
	defer tick.Stop()
	timeout := time.NewTimer(25 * time.Second)
	defer timeout.Stop()
	for {
		events, err := s.Events(ctx, owner, id, input.After)
		if err != nil {
			return
		}
		for _, e := range events {
			if e.Seq != input.After+1 {
				return
			}
			payload := gin.H{"status": e.Status, "step_id": e.StepID, "error_code": e.ErrorCode}
			if e.Status == harness.Succeeded {
				v, err = s.Snapshot(ctx, owner, id)
				if err != nil {
					return
				}
				payload["answer"] = v.Answer
			}
			response.StreamData(c, gin.H{"root_id": id, "run_id": id, "seq": e.Seq, "type": e.Type, "data": payload})
			input.After = e.Seq
			v.Status = e.Status
		}
		switch v.Status {
		case harness.Succeeded, harness.Canceled, harness.Failed, harness.NeedsReconciliation, harness.Paused:
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-timeout.C:
			return
		case <-tick.C:
		}
	}
}

// Live readers start from an authoritative view on every connection. A slow
// reader can skip intermediate chunks without dropping any text or commands.
func streamRun(c *gin.Context, s *harness.Service, owner model.Scope, v harness.RunView) {
	ctx := c.Request.Context()
	tick := time.NewTicker(120 * time.Millisecond)
	heartbeat := time.NewTicker(10 * time.Second)
	timeout := time.NewTimer(25 * time.Second)
	defer tick.Stop()
	defer heartbeat.Stop()
	defer timeout.Stop()
	snapshot := func() {
		response.StreamData(c, gin.H{"run_id": v.RunID, "type": "run.snapshot", "data": v})
	}
	snapshot()
	for v.Status == harness.Queued || v.Status == harness.Running {
		select {
		case <-ctx.Done():
			return
		case <-timeout.C:
			return
		case <-heartbeat.C:
			if _, err := c.Writer.WriteString(": keep-alive\n\n"); err != nil {
				return
			}
			c.Writer.Flush()
		case <-tick.C:
			deltas, refresh, err := s.Preview(ctx, owner, v)
			if err != nil {
				return
			}
			if refresh {
				v, err = s.Snapshot(ctx, owner, v.RunID)
				if err != nil {
					return
				}
				snapshot()
				continue
			}
			for _, d := range deltas {
				kind := "step.delta"
				if d.Thinking {
					kind = "step.thinking"
					v.Steps[d.Position].Thinking += d.Text
				} else {
					v.Steps[d.Position].Text += d.Text
				}
				response.StreamData(c, gin.H{"run_id": v.RunID, "type": kind, "data": d})
			}
		}
	}
}

func FindSubmission(c *gin.Context) {
	s := service(c)
	if s == nil {
		return
	}
	v, err := s.FindSubmission(c.Request.Context(), scope(c), c.Param("request_id"))
	send(c, v, err)
}
