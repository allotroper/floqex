package routes_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/library/deepcore/sandbox"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Count an actual code-node invocation independently of response IDs. The
// runner is local to these HTTP request contexts, with no external calls.
type workflowCounter struct {
	calls atomic.Int32
	fail  atomic.Bool
}

func (r *workflowCounter) Run(context.Context, sandbox.Request) (sandbox.Result, error) {
	r.calls.Add(1)
	if r.fail.Load() {
		return sandbox.Result{}, sandbox.ErrUnavailable
	}
	return sandbox.Result{ResultJSON: json.RawMessage(`{"output":"executed"}`)}, nil
}

func postWorkflow(ctx context.Context, router *gin.Engine, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(ctx, "POST", workflowPath, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func workflowResponse(t *testing.T, rec *httptest.ResponseRecorder, want int) gin.H {
	t.Helper()
	var envelope struct {
		Status int
		Data   gin.H
	}
	if rec.Code != want || rec.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(rec.Body.Bytes(), &envelope) != nil ||
		envelope.Status != 0 || envelope.Data["run_id"] == nil || envelope.Data["conversation_id"] == nil {
		t.Fatalf("unexpected workflow response, HTTP %d", rec.Code)
	}
	return envelope.Data
}

func concurrentWorkflowPosts(t *testing.T, ctx context.Context, router *gin.Engine, token, body string, want int) gin.H {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	results := make([]*httptest.ResponseRecorder, 4)
	start := make(chan struct{})
	var group sync.WaitGroup
	for i := range results {
		group.Go(func() {
			<-start
			results[i] = postWorkflow(ctx, router, token, body)
		})
	}
	close(start)
	group.Wait()
	run := workflowResponse(t, results[0], want)
	for _, response := range results[1:] {
		if !reflect.DeepEqual(run, workflowResponse(t, response, want)) {
			t.Fatal("concurrent duplicate did not return the original result")
		}
	}
	return run
}

func TestExternalWorkflowRequestID(t *testing.T) {
	testWorkflowDatabases(t, testWorkflowRequestID)
}

func testWorkflowRequestID(t *testing.T, dialect gorm.Dialector) {
	t.Helper()
	router, _, owner, _ := externalRouterDB(t, dialect)
	call := externalCalls(t, router)
	_, publish := workflowRelease(t, "30")
	_, publishOther := workflowRelease(t, "31")
	publishOther(echoRelease)
	issue := func(name string) string {
		t.Helper()
		return call("POST", keyPath, owner, gin.H{
			"name": name, "scopes": []string{"agents:run"}, "app_ids": []string{"30", "31"},
		}, 201)["secret"].(string)
	}
	key, other := issue("first"), issue("other")
	for _, invalid := range []string{" leading", "trailing\t", "a\x00b", "  ", strings.Repeat("界", 43)} {
		call("POST", workflowPath, key, gin.H{"query": "x", "request_id": invalid}, 422)
	}
	call("POST", workflowPath, key, gin.H{"query": "x", "request_id": strings.Repeat("界", 42) + "ab"}, 200)
	plain := gin.H{"query": "x"}
	first := call("POST", workflowPath, key, plain, 200)
	next := call("POST", workflowPath, key, plain, 200)
	if first["run_id"] == next["run_id"] || first["conversation_id"] == next["conversation_id"] {
		t.Fatal("requests without identifiers shared a run or conversation")
	}

	publish(workflowWithInputs)
	const ordered = `{"request_id":"order","query":"same","inputs":{"城市":"杭州","data":{"id":1900000000000000001,"tags":[1,2]}}}`
	const reordered = `{"inputs":{"data":{"tags":[1,2],"id":1900000000000000001},"城市":"杭州"},"query":"same","request_id":"order"}`
	original := call("POST", workflowPath, key, json.RawMessage(ordered), 200)
	if got := call("POST", workflowPath, key, json.RawMessage(reordered), 200); !reflect.DeepEqual(original, got) {
		t.Fatal("JSON field order changed the replay")
	}
	for _, changed := range []string{
		strings.Replace(ordered, "same", "different", 1),
		strings.Replace(ordered, "1900000000000000001", "1900000000000000002", 1),
		strings.Replace(ordered, "[1,2]", "[2,1]", 1),
		strings.Replace(ordered, `"query"`, `"conversation_id":"123","query"`, 1),
	} {
		call("POST", workflowPath, key, json.RawMessage(changed), 409)
	}

	publish(`{"workflow":{"graph":{"nodes":[
		{"id":"aabbccdd","slug":"start"},
		{"id":"11223344","slug":"code","language":"python","code":"def main(args): return {'output':'executed'}"},
		{"id":"bbbbbbbb","slug":"output_message","inputs":{"data":[{"name":"output","value":"{{11223344.output}}"}]}}
	],"edges":[{"from_node_id":"aabbccdd","to_node_id":"11223344"},{"from_node_id":"11223344","to_node_id":"bbbbbbbb"}]}}}`)
	counter := &workflowCounter{}
	ctx := sandbox.WithRunner(t.Context(), counter)
	post := func(token, body string) *httptest.ResponseRecorder {
		return postWorkflow(ctx, router, token, body)
	}
	const body = `{"query":"same","request_id":"once"}`
	run := concurrentWorkflowPosts(t, ctx, router, key, body, 200)
	if counter.calls.Load() != 1 || run["status"] != "succeeded" || run["answer"] != "executed" {
		t.Fatal("concurrent duplicate did not share one execution")
	}
	differentKey := workflowResponse(t, post(other, body), 200)
	differentApp := call("POST", agentsPath+"/31/runs", key, json.RawMessage(body), 200)
	for _, independent := range []gin.H{differentKey, differentApp} {
		if independent["run_id"] == run["run_id"] || independent["conversation_id"] == run["conversation_id"] {
			t.Fatal("request identifier shared across keys or apps")
		}
	}
	counter.fail.Store(true)
	const failure = `{"query":"same","request_id":"failure"}`
	if post(key, failure).Code != 502 {
		t.Fatal("expected workflow execution failure")
	}
	counter.fail.Store(false)
	if post(key, failure).Code != 502 || counter.calls.Load() != 3 {
		t.Fatal("failed workflow executed again on retry")
	}
	publish(strings.Replace(echoRelease, `"slug":"start"`, `"slug":"start","async":true`, 1))
	if !reflect.DeepEqual(run, workflowResponse(t, post(key, body), 200)) || post(key, failure).Code != 502 || counter.calls.Load() != 3 {
		t.Fatal("republish changed the original delivery mode or outcome")
	}
	if got := call("POST", workflowPath, key, json.RawMessage(reordered), 200); !reflect.DeepEqual(original, got) {
		t.Fatal("replay was validated against a newer input schema")
	}
}
