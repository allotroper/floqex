package routes_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	model "github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/external"
	"github.com/allotroper/floqex/api/app/services/harness"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type interruptedStream struct {
	runID  string
	cancel context.CancelFunc
}

func (s *interruptedStream) Start(id, _ string) error {
	s.runID = id
	return nil
}
func (s *interruptedStream) Delta(string) error {
	s.cancel()
	return context.Canceled
}

func TestExternalWorkflowRequestFailure(t *testing.T) {
	testWorkflowDatabases(t, func(t *testing.T, dialect gorm.Dialector) {
		router, db, owner, _ := externalRouterDB(t, dialect)
		call := externalCalls(t, router)
		key := call("POST", keyPath, owner, gin.H{
			"name": "test", "scopes": []string{"agents:run"}, "app_ids": []string{"30"},
		}, 201)["secret"].(string)
		p, err := apikey.Authenticate(db, key, apikey.ScopeRun, "30")
		if err != nil {
			t.Fatal(err)
		}
		_, publish := workflowRelease(t, "30")
		publish(strings.Replace(echoRelease, `"slug":"start"`, `"slug":"start","stream":true`, 1))
		// A write failure cancels the request after the graph has produced
		// output. The retry must see a terminal failure, not execute again.
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		sink := &interruptedStream{cancel: cancel}
		in := external.Request{Query: "cancel", RequestID: "disconnect"}
		if _, err := external.Run(ctx, db, p, "30", in, sink); !errors.Is(err, context.Canceled) || sink.runID == "" {
			t.Fatal("did not exercise a canceled streaming request", err)
		}
		retry, stop := context.WithTimeout(t.Context(), 2*time.Second)
		defer stop()
		if _, err := external.Run(retry, db, p, "30", in, nil); !errors.Is(err, external.ErrRun) {
			t.Fatal("interrupted stream was run again or left pending", err)
		}
		var row model.WorkflowRequest
		if err := db.Where("run_id=?", sink.runID).Take(&row).Error; err != nil || row.Status != harness.Failed || row.Answer != "" {
			t.Fatal("recorded incomplete output", err)
		}
		// Simulate an API process disappearing after reservation.
		if err := db.Model(&row).Updates(map[string]any{"status": harness.Running, "created_at": time.Now().Add(-time.Hour)}).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := external.Run(retry, db, p, "30", in, nil); !errors.Is(err, external.ErrRun) {
			t.Fatal("abandoned run was retried or remained pending", err)
		}

		publish(strings.Replace(echoRelease, `"slug":"start"`, `"slug":"start","async":true`, 1))
		// A failure inserting the job must roll back its request reservation.
		blocked := true
		if err := db.Callback().Create().Before("gorm:create").Register("test:queue_down", func(tx *gorm.DB) {
			if blocked && tx.Statement.Table == "api_workflow_runs" {
				tx.AddError(errors.New("queue unavailable"))
			}
		}); err != nil {
			t.Fatal(err)
		}
		body := gin.H{"query": "accepted once", "request_id": "queue"}
		call("POST", workflowPath, key, body, 500)
		var count int64
		if err := db.Model(&model.WorkflowRequest{}).Where("request_id=?", "queue").Count(&count).Error; err != nil || count != 0 {
			t.Fatal("failed enqueue left a request reservation", err)
		}
		blocked = false
		receipt := call("POST", workflowPath, key, body, 202)
		if receipt["status"] != harness.Queued || receipt["run_id"] == nil {
			t.Fatal("request could not be retried after a failed enqueue")
		}
	})
}
