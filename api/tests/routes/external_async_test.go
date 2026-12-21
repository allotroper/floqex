package routes_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	model "github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/app/services/external"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestExternalWorkflowAsync(t *testing.T) {
	testWorkflowDatabases(t, testAsyncWorkflow)
}

func testWorkflowDatabases(t *testing.T, test func(*testing.T, gorm.Dialector)) {
	t.Helper()
	t.Run("SQLite", func(t *testing.T) { test(t, sqlite.Open(":memory:")) })
	if port := os.Getenv("FLOQEX_TEST_HARNESS_PG_PORT"); port != "" {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			t.Fatal("invalid isolated test PostgreSQL port")
		}
		dsn := "host=127.0.0.1 user=postgres sslmode=disable dbname=harness_test port=" + port
		admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
		if err != nil {
			t.Fatal(err)
		}
		conn, err := admin.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		schema := fmt.Sprintf("workflow_api_test_%d", time.Now().UnixNano())
		if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
				t.Error(err)
			}
		})
		t.Run("Postgres", func(t *testing.T) { test(t, postgres.Open(dsn+" search_path="+schema)) })
	}
}

func testAsyncWorkflow(t *testing.T, dialect gorm.Dialector) {
	t.Helper()
	router, db, owner, _ := externalRouterDB(t, dialect)
	call := externalCalls(t, router)
	save, publish := workflowRelease(t, "30")
	asAsync := func(raw string) string {
		return strings.Replace(raw, `"slug":"start"`, `"slug":"start","async":true`, 1)
	}
	issue := func(name string, scopes ...string) (string, string) {
		t.Helper()
		out := call("POST", keyPath, owner, gin.H{"name": name, "scopes": scopes, "app_ids": []string{"30", "31"}}, 201)
		return out["secret"].(string), out["key"].(map[string]any)["id"].(string)
	}
	secret, _ := issue("查询与调用", "agents:read", "agents:run", "runs:read")
	other, _ := issue("其他调用方", "runs:read")
	runOnly, key := issue("只调用", "agents:run")
	checkCatalog := func(want bool) {
		t.Helper()
		raw := call("GET", agentsPath, secret, nil, 200)["agents"].([]any)
		for _, item := range raw {
			app := item.(map[string]any)
			if app["id"] == "30" {
				if (app["async"] == true) != want || app["stream"] != false {
					t.Fatal("catalog returned a draft or conflicting response mode")
				}
				return
			}
		}
		t.Fatal("missing agent")
	}
	if err := save(asAsync(strings.Replace(echoRelease, `"slug":"start"`, `"slug":"start","stream":true`, 1))); err == nil {
		t.Fatal("async + stream conflict accepted")
	}
	if err := save(asAsync(workflowWithInputs)); err != nil {
		t.Fatal(err)
	}
	checkCatalog(false)
	publish(asAsync(workflowWithInputs))
	checkCatalog(true)
	call("POST", workflowPath, secret, gin.H{"query": "缺少必填字段"}, 422)
	call("POST", workflowPath, secret, gin.H{"query": "x", "async": false}, 400)
	// Identical unkeyed submissions still create independent jobs.
	plain := gin.H{"query": "询价", "conversation_id": "321", "inputs": gin.H{"城市": "杭州", "rush": false, "quantity": 0}}
	var previous string
	for range 2 {
		receipt := call("POST", workflowPath, secret, plain, 202)
		id := receipt["run_id"].(string)
		if id == previous || receipt["status"] != "queued" || len(receipt) != 3 {
			t.Fatal("unkeyed submission reused a job")
		}
		if worked, err := external.ProcessWorkflow(t.Context(), db); err != nil || !worked {
			t.Fatal("unkeyed job not processed", err)
		}
		if got := call("GET", workflowPath+"/"+id, secret, nil, 200); got["answer"] != "询价|321|杭州|0|false||||默认内容!" {
			t.Fatal("wrong answer for unkeyed job")
		}
		previous = id
	}
	in := gin.H{"request_id": "async", "query": "询价", "conversation_id": "321", "inputs": gin.H{"城市": "杭州", "rush": false, "quantity": 0}}
	body, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	accepted := concurrentWorkflowPosts(t, t.Context(), router, secret, string(body), 202)
	if len(accepted) != 3 || accepted["status"] != "queued" || accepted["conversation_id"] != "321" {
		t.Fatal("submission must only report receipt")
	}
	id := accepted["run_id"].(string)
	retry := json.RawMessage(`{"query":"询价","inputs":{"城市":"杭州","rush":false,"quantity":0},"request_id":"async","conversation_id":"321"}`)
	if got := call("POST", workflowPath, secret, retry, 202); got["run_id"] != id || got["conversation_id"] != "321" || got["status"] != "queued" || len(got) != 3 {
		t.Fatal("reordered inputs did not replay the pending receipt")
	}
	call("POST", workflowPath, secret, gin.H{"request_id": "async", "query": "询价", "conversation_id": "321", "inputs": gin.H{"城市": "上海", "rush": false, "quantity": 0}}, 409)
	path := workflowPath + "/" + id
	if state := call("GET", path, secret, nil, 200); state["status"] != "queued" || len(state) != 3 {
		t.Fatal("wrong queued state")
	}
	call("GET", path, other, nil, 404)
	call("GET", path, runOnly, nil, 403)
	call("GET", agentsPath+"/31/runs/"+id, secret, nil, 404)
	call("GET", workflowPath+"/0"+id, secret, nil, 404)

	// Changing the public graph before processing must not change this run.
	publish(echoRelease)
	checkCatalog(false)
	var claims atomic.Int32
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			worked, err := external.ProcessWorkflow(t.Context(), db)
			if err != nil {
				t.Error(err)
			}
			if worked {
				claims.Add(1)
			}
		})
	}
	wg.Wait()
	if claims.Load() != 1 {
		t.Fatalf("claimed submission %d times", claims.Load())
	}
	done := call("GET", path, secret, nil, 200)
	if done["status"] != "succeeded" || done["answer"] != "询价|321|杭州|0|false||||默认内容!" || done["run_id"] != id || done["conversation_id"] != "321" || len(done) != 4 {
		t.Fatal("wrong final answer from pinned graph")
	}
	call("GET", path, other, nil, 404)

	if got := call("POST", workflowPath, secret, in, 202); got["run_id"] != id || got["conversation_id"] != "321" || got["status"] != "succeeded" || len(got) != 3 {
		t.Fatal("replay after republish changed mode or disclosed the answer")
	}
	// A failed execution must not turn its receipt into a successful result.
	publish(asAsync(strings.Replace(echoRelease, `"to_node_id":"bbbbbbbb"`, `"to_node_id":"aabbccdd"`, 1)))
	failure := gin.H{"request_id": "broken", "query": "执行失败"}
	broken := call("POST", workflowPath, secret, failure, 202)
	if worked, err := external.ProcessWorkflow(t.Context(), db); err != nil || !worked {
		t.Fatalf("failed graph completion: %v", err)
	}
	failed := call("GET", workflowPath+"/"+broken["run_id"].(string), secret, nil, 200)
	if failed["status"] != "failed" || failed["error_code"] != "run_failed" || failed["answer"] != nil {
		t.Fatal("failed workflow returned a partial answer")
	}

	publish(asAsync(echoRelease))
	if got := call("POST", workflowPath, secret, failure, 202); got["run_id"] != broken["run_id"] || got["conversation_id"] != broken["conversation_id"] || got["status"] != "failed" || len(got) != 3 {
		t.Fatal("failed execution was not replayed as a receipt")
	}
	if worked, err := external.ProcessWorkflow(t.Context(), db); err != nil || worked {
		t.Fatal("a completed or failed replay enqueued another job", err)
	}
	queued := call("POST", workflowPath, runOnly, gin.H{"query": "无权限"}, 202)
	runID := queued["run_id"].(string)
	call("GET", workflowPath+"/"+runID, runOnly, nil, 403)
	call("PUT", keyPath+"/"+key, owner, gin.H{"name": "仅查记录", "revision": 1, "enabled": true, "scopes": []string{"runs:read"}, "app_ids": []string{"30"}}, 200)
	if worked, err := external.ProcessWorkflow(t.Context(), db); err != nil || !worked {
		t.Fatalf("authorization recheck: %v", err)
	}
	if result := call("GET", workflowPath+"/"+runID, runOnly, nil, 200); result["status"] != "failed" || result["error_code"] != "authorization_revoked" || result["answer"] != nil {
		t.Fatal("processed after authorization removed")
	}

	// Never retry a task that may already have made an external call.
	stale := call("POST", workflowPath, secret, gin.H{"query": "中断"}, 202)
	if err := db.Model(&model.WorkflowRun{}).Where("id=?", stale["run_id"]).Updates(map[string]any{"status": "running", "started_at": time.Now().Add(-time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	if worked, err := external.ProcessWorkflow(t.Context(), db); err != nil || worked {
		t.Fatalf("stale task retried: %v", err)
	}
	if result := call("GET", workflowPath+"/"+stale["run_id"].(string), secret, nil, 200); result["error_code"] != "interrupted" || result["status"] != "failed" {
		t.Fatal("stale task not closed")
	}

	// Exercise the long-running worker and its shutdown, including omitted inputs.
	queued = call("POST", workflowPath, secret, gin.H{"query": "自动领取"}, 202)
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() { defer close(stopped); external.ServeWorkflows(ctx, db) }()
	defer func() { cancel(); <-stopped }()
	deadline := time.Now().Add(4 * time.Second)
	for {
		result := call("GET", workflowPath+"/"+queued["run_id"].(string), secret, nil, 200)
		if result["status"] == "succeeded" && result["answer"] == "已发布 自动领取" && result["conversation_id"] == queued["conversation_id"] {
			break
		}
		if time.Now().After(deadline) || result["status"] == "failed" {
			t.Fatalf("background completion failed: %v", result["error_code"])
		}
		time.Sleep(10 * time.Millisecond)
	}
	var n int64
	if err := db.Model(&model.WorkflowRun{}).Where("payload<>''").Count(&n).Error; err != nil || n != 0 {
		t.Fatal("completed requests should be cleared")
	}
}
