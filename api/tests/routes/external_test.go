package routes_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/services/workflow"
	"github.com/allotroper/floqex/api/database/migrations"
	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/jwt"
	"github.com/allotroper/floqex/api/library/migrate"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/allotroper/floqex/api/routes"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	apiWorkspace = "1900000000000000001"
	keyPath      = "/v1/workspace/" + apiWorkspace + "/api-keys"
	agentsPath   = "/v1/external/agents"
	workflowPath = agentsPath + "/30/runs"
	echoRelease  = `{"workflow":{"graph":{"nodes":[
 {"id":"aabbccdd","slug":"start"},
 {"id":"bbbbbbbb","slug":"output_message","inputs":{"data":[{"name":"output","value":"已发布 {{aabbccdd.text}}"}]}}
 ],"edges":[{"from_node_id":"aabbccdd","to_node_id":"bbbbbbbb"}]}}}`
)

func externalRouter(t *testing.T) (*gin.Engine, *gorm.DB, string, string) {
	t.Helper()
	return externalRouterDB(t, sqlite.Open(":memory:"))
}

func externalRouterDB(t *testing.T, dialect gorm.Dialector) (*gin.Engine, *gorm.DB, string, string) {
	t.Helper()
	t.Setenv("APPENV_API_KEY_ENCRYPTION_KEY", strings.Repeat("x", 32))
	db, err := gorm.Open(dialect, &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if dialect.Name() == "sqlite" {
		sql.SetMaxOpenConns(1)
	}
	old, zone, node := database.DB, app.Timezone, snowflake.Node
	database.DB, app.Timezone = db, time.UTC
	snowflake.InitSnowflakeNode()
	t.Cleanup(func() { database.DB, app.Timezone, snowflake.Node = old, zone, node; sql.Close() })
	t.Setenv("app.key", rand.Text())
	t.Setenv("jwt.expire_time", "10")
	migrations.Initialize()
	m := migrate.Migrator{Folder: "../../database/migrations", DB: db, Migrator: db.Migrator()}
	if err = m.Up(); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"UPDATE system_settings SET initialized_at=CURRENT_TIMESTAMP WHERE id=1",
		"INSERT INTO users(id,name) VALUES(20,'Owner'),(21,'Member')",
		"INSERT INTO workspaces(id,name,type) VALUES(" + apiWorkspace + ",'开发工作空间','custom'),(1900000000000000002,'其他空间','custom')",
		"INSERT INTO workspace_has_users(id,workspace_id,user_id,role) VALUES(1," + apiWorkspace + ",20,'owner'),(2," + apiWorkspace + ",21,'member')",
		"INSERT INTO core_apps(id,workspace_id,name,mode) VALUES(30," + apiWorkspace + ",'知识库助手','workflow'),(31," + apiWorkspace + ",'文本摘要','workflow'),(32," + apiWorkspace + ",'未发布','workflow')",
	} {
		if err = db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"30", "31"} {
		raw := json.RawMessage(echoRelease)
		if err = db.Create(&core_app_release.CoreAppRelease{AppId: id, WorkspaceId: apiWorkspace, Mode: "workflow", Enabled: true, OverrideConfigs: &raw}).Error; err != nil {
			t.Fatal(err)
		}
	}
	router := gin.New()
	routes.RegisterAPIRoutes(router)
	return router, db, jwt.NewJWT().IssueToken("20", "Owner", 0), jwt.NewJWT().IssueToken("21", "Member", 0)
}

func externalCalls(t *testing.T, router *gin.Engine) func(string, string, string, any, int) gin.H {
	secrets := make(map[string]string)
	return func(method, path, token string, body any, want int) gin.H {
		t.Helper()
		input, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(input))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: got HTTP %d, want %d", method, path, rec.Code, want)
		}
		bodyText := rec.Body.String()
		if strings.Contains(bodyText, `"digest"`) || strings.Contains(bodyText, `"secret_ciphertext"`) {
			t.Fatal("credential storage fields leaked")
		}
		for id, secret := range secrets {
			allowed := 0
			if method == "POST" && want == 200 && path == keyPath+"/"+id+"/reveal" {
				allowed = 1
			}
			if strings.Count(bodyText, secret) > allowed {
				t.Fatal("credential leaked")
			}
		}
		var envelope struct {
			Status  int
			Message string
			Data    json.RawMessage
		}
		if err = json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil || (envelope.Status == 0) != (want < 300) {
			t.Fatalf("unexpected envelope: %v", err)
		}
		if (want < 300 || want != 401 && strings.HasSuffix(path, "/reveal")) && rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("cacheable response")
		}
		if want >= 300 {
			return gin.H{"message": envelope.Message}
		}
		var out gin.H
		if len(envelope.Data) > 0 && envelope.Data[0] == '{' {
			if err = json.Unmarshal(envelope.Data, &out); err != nil {
				t.Fatal(err)
			}
		}
		if secret, ok := out["secret"].(string); ok && secret != "" && want == 201 {
			id := out["key"].(map[string]any)["id"].(string)
			secrets[id] = secret
		}
		return out
	}
}

func TestExternalAgentAPI(t *testing.T) {
	router, db, owner, member := externalRouter(t)
	call := externalCalls(t, router)
	input := gin.H{"name": "业务系统", "scopes": []string{"agents:read"}, "app_ids": []string{"30"}, "enabled": true}
	call("GET", keyPath, "", nil, 401)
	call("GET", "/v1/workspace/1900000000000000002/api-keys", owner, nil, 403)
	call("POST", keyPath, member, input, 403)
	call("GET", agentsPath, owner, nil, 401)
	call("POST", keyPath, owner, gin.H{"name": "草稿", "scopes": []string{"agents:run"}, "app_ids": []string{"32"}}, 422)
	created := call("POST", keyPath, owner, input, 201)
	secret := created["secret"].(string)
	row := created["key"].(map[string]any)
	if secret == "" || strings.Contains(row["masked_key"].(string), secret) {
		t.Fatal("invalid key mask")
	}
	id := row["id"].(string)
	call("GET", keyPath, secret, nil, 401)
	catalog := call("GET", keyPath, member, nil, 200)
	if catalog["can_manage"] != false || len(catalog["keys"].([]any)) != 0 || len(catalog["apps"].([]any)) != 2 || catalog["external_api_base_url"] != "" {
		t.Fatal("member key visibility")
	}
	const server = "https://gateway.example.com:8443"
	if err := db.Exec("UPDATE system_settings SET server_url=?, api_prefix='/team/api' WHERE id=1", server).Error; err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{member, owner} {
		data := call("GET", keyPath, user, nil, 200)
		if len(data) != 4 || data["external_api_base_url"] != server+"/team/api/v1/external" {
			t.Fatal("expected only the public API base URL alongside the key catalog")
		}
	}
	agents := call("GET", agentsPath, secret, nil, 200)["agents"].([]any)
	if len(agents) != 1 || len(agents[0].(map[string]any)) != 4 || agents[0].(map[string]any)["stream"] != false || agents[0].(map[string]any)["id"] != "30" {
		t.Fatal("wrong agent projection")
	}
	q := gin.H{"query": "问题 {{bbbbbbbb.output}}"}
	call("POST", workflowPath, secret, q, 403)
	input["scopes"] = []string{"agents:run"}
	input["revision"] = 1
	item := keyPath + "/" + id
	call("PUT", item, member, input, 403)
	call("PUT", item, owner, input, 200)
	call("PUT", item, owner, input, 409)
	call("GET", agentsPath, secret, nil, 403)
	call("POST", agentsPath+"/31/runs", secret, q, 403)
	call("GET", workflowPath+"/1", secret, nil, 403)
	call("POST", workflowPath, secret, gin.H{"query": "x", "workspace_id": "10"}, 400)
	call("POST", workflowPath, secret, gin.H{"query": "x", "conversation_id": "-1"}, 422)
	call("POST", workflowPath, secret, gin.H{"query": ""}, 422)
	call("POST", workflowPath, secret, gin.H{"query": strings.Repeat("x", 33<<10)}, 422)
	reply := call("POST", workflowPath, secret, q, 200)
	if reply["status"] != "succeeded" || reply["answer"] != "已发布 问题 {{bbbbbbbb.output}}" || reply["run_id"] == "" || reply["conversation_id"] == "" || len(reply) != 4 {
		t.Fatal("missing final answer or private data exposed")
	}
	q["conversation_id"] = reply["conversation_id"]
	if next := call("POST", workflowPath, secret, q, 200); next["conversation_id"] != reply["conversation_id"] || next["run_id"] == reply["run_id"] {
		t.Fatal("incorrect continuation")
	}
	catalog = call("GET", keyPath, owner, nil, 200)
	if catalog["can_manage"] != true || catalog["keys"].([]any)[0].(map[string]any)["last_used_at"] == nil {
		t.Fatal("last use not recorded")
	}

	// A caller cannot access global chat IDs through an old release or
	// receive a successful response when the execution graph is invalid.
	replace := func(raw string) {
		t.Helper()
		if err := db.Exec("UPDATE core_app_releases SET override_configs=? WHERE app_id=30", []byte(raw)).Error; err != nil {
			t.Fatal(err)
		}
	}
	replace(strings.Replace(echoRelease, `"nodes":[`, `"nodes":[{"slug":"conversation","id":"12345678"},`, 1))
	call("POST", workflowPath, secret, q, 422)
	replace(strings.Replace(echoRelease, `"nodes":[`, `"nodes":[{"slug":"code","id":"12345678","inputs":{"data":[{"name":"code","value":"{{aabbccdd.text}}"}]}},`, 1))
	call("POST", workflowPath, secret, q, 422)
	// Matching a populated library without an embedding configuration fails
	// before any RPC. Only the exact key + conversation should hit this path.
	replace(strings.Replace(echoRelease, `"nodes":[`, `"nodes":[
		{"slug":"memory_read","id":"12345678","retrieval_method":{"search_method":"semantic_search"},
		"inputs":{"data":[{"name":"source_id","value":"99"},{"name":"content","value":"{{aabbccdd.text}}"}]}},`, 1))
	for i, scope := range []string{"memory", "user:20", "user:" + id} {
		if err := db.Exec("INSERT INTO core_memory_libraries(id,workspace_id,app_id,scope,source_type,source_id,enable) VALUES(?,?,30,?,'conversation',99,true)",
			i+1, apiWorkspace, scope).Error; err != nil {
			t.Fatal(err)
		}
	}
	call("POST", workflowPath, secret, gin.H{"query": "hello", "conversation_id": "98"}, 200)
	call("POST", workflowPath, secret, gin.H{"query": "hello", "conversation_id": "99"}, 502)
	other := call("POST", keyPath, owner, gin.H{"name": "第二个服务", "scopes": []string{"agents:run"}, "app_ids": []string{"30"}}, 201)
	call("POST", workflowPath, other["secret"].(string), gin.H{"query": "hello", "conversation_id": "99"}, 200)
	call("DELETE", keyPath+"/"+other["key"].(map[string]any)["id"].(string)+"?revision=1", owner, nil, 200)
	replace(strings.Replace(echoRelease, `"to_node_id":"bbbbbbbb"`, `"to_node_id":"aabbccdd"`, 1))
	call("POST", workflowPath, secret, q, 502)
	replace(strings.Replace(echoRelease, "已发布", "重新发布", 1))
	if call("POST", workflowPath, secret, q, 200)["answer"] != "重新发布 问题 {{bbbbbbbb.output}}" {
		t.Fatal("stale release")
	}
	for _, table := range []string{"plaza_chat_conversations", "plaza_chat_messages", "core_conversations"} {
		var count int64
		if err := db.Table(table).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("unexpected chat access %s: %v", table, err)
		}
	}
	input["enabled"], input["revision"] = false, 2
	call("PUT", item, owner, input, 200)
	call("POST", workflowPath, secret, q, 401)
	input["enabled"], input["revision"] = true, 3
	call("PUT", item, owner, input, 200)
	call("POST", workflowPath, secret, q, 200)
	call("DELETE", item+"?revision=3", owner, nil, 409)
	call("DELETE", item+"?revision=4", owner, nil, 200)
	call("POST", workflowPath, secret, q, 401)
	if len(call("GET", keyPath, owner, nil, 200)["keys"].([]any)) != 0 {
		t.Fatal("revoked key still present")
	}
	if err := db.Exec("UPDATE system_settings SET initialized_at=NULL").Error; err != nil {
		t.Fatal(err)
	}
	call("GET", agentsPath, "", nil, 403)
	call("GET", keyPath, owner, nil, 403)
}

const workflowWithInputs = `{"workflow":{"graph":{"nodes":[
 {"id":"aabbccdd","slug":"start","inputs":{"data":[
   {"name":"text","type":"string"},{"name":"conversation_id","type":"string"},
   {"name":"城市","type":"string","required":true},
   {"name":"quantity","type":"int","value":2},
   {"name":"rush","type":"bool","value":true},
   {"name":"discount","type":"float","value":""},
   {"name":"tags","type":"array","value":null},
   {"name":"data","type":"object"},
   {"name":"note","type":"string","value":"默认内容"}
 ]},"outputs":{"data":[{"name":"obsolete","type":"string"}]}},
 {"id":"bbbbbbbb","slug":"output_message","inputs":{"data":[{"name":"output","value":"{{aabbccdd.text}}|{{aabbccdd.conversation_id}}|{{aabbccdd.城市}}|{{aabbccdd.quantity}}|{{aabbccdd.rush}}|{{aabbccdd.discount}}|{{aabbccdd.tags}}|{{aabbccdd.data}}|{{aabbccdd.note}}!"}]}}
 ],"edges":[{"from_node_id":"aabbccdd","to_node_id":"bbbbbbbb"}]}}}`

func workflowRelease(t *testing.T, appID string) (func(string) error, func(string)) {
	t.Helper()
	app := core_app.Get(appID)
	save := func(snapshot string) error {
		t.Helper()
		var payload struct {
			Workflow struct{ Graph json.RawMessage }
		}
		if err := json.Unmarshal([]byte(snapshot), &payload); err != nil {
			t.Fatal(err)
		}
		_, err := workflow.SaveAppWorkflow(app, "20", payload.Workflow.Graph)
		return err
	}
	publish := func(snapshot string) {
		t.Helper()
		if err := save(snapshot); err != nil {
			t.Fatal(err)
		}
		if _, err := workflow.PublishAppWorkflow(app, "20"); err != nil {
			t.Fatal(err)
		}
	}
	return save, publish
}

func TestExternalWorkflowInputs(t *testing.T) {
	router, _, owner, member := externalRouter(t)
	call := externalCalls(t, router)
	save, publish := workflowRelease(t, "30")
	publish(workflowWithInputs)
	if err := save(echoRelease); err != nil { // The draft no longer contains the published fields.
		t.Fatal(err)
	}
	secret := call("POST", keyPath, owner, gin.H{
		"name": "订单", "scopes": []string{"agents:read", "agents:run"}, "app_ids": []string{"30"},
	}, 201)["secret"].(string)
	// The session catalog and the scoped API must show the same safe projection.
	checkFields := func(apps []any) {
		t.Helper()
		for _, raw := range apps {
			app := raw.(map[string]any)
			if app["id"] != "30" {
				continue
			}
			fields, ok := app["input_fields"].([]any)
			data, _ := json.Marshal(app)
			if !ok || len(fields) != 7 || strings.Contains(string(data), "默认内容") ||
				strings.Contains(string(data), "value") || strings.Contains(string(data), "aabbccdd") ||
				fields[0].(map[string]any)["name"] != "城市" || fields[0].(map[string]any)["required"] != true ||
				fields[1].(map[string]any)["has_default"] != true || fields[3].(map[string]any)["has_default"] != nil ||
				fields[5].(map[string]any)["type"] != "object" {
				t.Fatal("incorrect public start schema")
			}
			return
		}
		t.Fatal("missing workflow")
	}
	checkFields(call("GET", keyPath, member, nil, 200)["apps"].([]any))
	agents := call("GET", agentsPath, secret, nil, 200)["agents"].([]any)
	if len(agents) != 1 {
		t.Fatal("agent allowlist bypassed")
	}
	checkFields(agents)
	run := func(raw string, want int) gin.H {
		t.Helper()
		return call("POST", workflowPath, secret, json.RawMessage(`{"query":"询价","conversation_id":"123","inputs":`+raw+`}`), want)
	}
	if got := run(`{"城市":"苏州"}`, 200)["answer"]; got != "询价|123|苏州|2|true||||默认内容!" {
		t.Fatalf("missing defaults: %v", got)
	}
	const values = `{"城市":"{{bbbbbbbb.output}}","quantity":0,"rush":false,"discount":0.25,"tags":["A",null],"data":{"id":1900000000000000001},"note":""}`
	if got := run(values, 200)["answer"]; got != `询价|123|{{bbbbbbbb.output}}|0|false|0.25|["A",null]|{"id":1900000000000000001}|!` {
		t.Fatalf("incorrect workflow input values: %v", got)
	}
	if got := call("POST", workflowPath, secret, gin.H{"query": "x"}, 422)["message"].(string); !strings.Contains(got, "inputs.城市") {
		t.Fatal("required field missing from error")
	}
	for _, invalid := range []string{`null`, `[]`, `""`, `{}`, `{"城市":null}`, `{"城市":"a","城市":"b"}`} {
		run(invalid, 422)
	}
	for _, invalid := range []string{`"text":"x"`, `"conversation_id":"999"`, `"workspace_id":"1"`, `"user_id":"20"`, `"obsolete":"x"`, `"quantity":"2"`, `"quantity":0.1`, `"quantity":9007199254740992`, `"discount":1e999`, `"rush":0`, `"tags":{}`, `"data":[]`, `"note":null`, `"note":"x\u0000"`} {
		run(`{"城市":"杭州",`+invalid+`}`, 422)
	}
	legacy := strings.Replace(echoRelease, `"slug":"start"`, `"slug":"start","outputs":{"data":[{"name":"legacy","type":"bool","required":true}]}`, 1)
	publish(strings.Replace(legacy, "已发布", "{{aabbccdd.legacy}}", 1))
	run(values, 422)
	if got := run(`{"legacy":false}`, 200)["answer"]; got != "false 询价" {
		t.Fatal("legacy start fields not read from latest release")
	}
	publish(strings.Replace(workflowWithInputs, `"note"`, `"quantity"`, 1))
	run(values, 422)
	call("GET", keyPath, owner, nil, 200)
}

func TestExternalWorkflowStream(t *testing.T) {
	router, _, owner, _ := externalRouter(t)
	call := externalCalls(t, router)
	enable := strings.Replace(workflowWithInputs, `"slug":"start"`, `"slug":"start","stream":true`, 1)
	_, publish := workflowRelease(t, "30")
	publish(enable)
	secret := call("POST", keyPath, owner, gin.H{"name": "stream", "scopes": []string{"agents:read", "agents:run"}, "app_ids": []string{"30"}}, 201)["secret"].(string)
	agent := call("GET", agentsPath, secret, nil, 200)["agents"].([]any)[0].(map[string]any)
	if agent["stream"] != true || agent["input_fields"] == nil {
		t.Fatal("missing stream metadata")
	}
	call("POST", workflowPath, secret, gin.H{"query": "x"}, 422)
	call("POST", workflowPath, secret, gin.H{"query": "x", "stream": false}, 400)
	invoke := func(body string) []gin.H {
		t.Helper()
		req := httptest.NewRequest("POST", workflowPath, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != 200 || !w.Flushed || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") || w.Header().Get("X-Accel-Buffering") != "no" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("wrong streaming response: status %d", w.Code)
		}
		var events []gin.H
		for line := range strings.SplitSeq(w.Body.String(), "\n\n") {
			if line == "" || strings.HasPrefix(line, ":") {
				continue
			}
			payload, ok := strings.CutPrefix(line, "data: ")
			var event gin.H
			if !ok || json.Unmarshal([]byte(payload), &event) != nil || len(event) != 2 || strings.Contains(payload, "aabbccdd") || strings.Contains(payload, secret) {
				t.Fatal("invalid event or leaked workflow details")
			}
			events = append(events, event)
		}
		return events
	}
	const plain = `{"query":"价格","conversation_id":"123","inputs":{"城市":"上海"}}`
	events := invoke(plain)
	if len(events) != 3 || events[0]["type"] != "run.started" || events[1]["type"] != "message.delta" || events[2]["type"] != "run.completed" {
		t.Fatal("expected start, answer and completion")
	}
	start := events[0]["data"].(map[string]any)
	answer := events[2]["data"].(map[string]any)
	if start["conversation_id"] != "123" || start["run_id"] == nil || start["run_id"] != answer["run_id"] || answer["status"] != "succeeded" ||
		answer["answer"] != "价格|123|上海|2|true||||默认内容!" || answer["answer"] != events[1]["data"].(map[string]any)["text"] {
		t.Fatal("final result mismatch")
	}
	if next := invoke(plain); len(next) != 3 || next[0]["data"].(map[string]any)["run_id"] == start["run_id"] {
		t.Fatal("unkeyed stream reused a run")
	}
	const success = `{"request_id":"stream","query":"价格","inputs":{"城市":"上海"}}`
	events = invoke(success)
	if len(events) != 3 || events[0]["type"] != "run.started" || events[1]["type"] != "message.delta" || events[2]["type"] != "run.completed" {
		t.Fatal("expected a successful keyed stream")
	}
	publish(strings.Replace(enable, `"to_node_id":"bbbbbbbb"`, `"to_node_id":"aabbccdd"`, 1))
	if unkeyed := invoke(plain); len(unkeyed) != 2 || unkeyed[1]["type"] != "run.failed" {
		t.Fatal("invalid graph must end with a failed stream without a request ID")
	}
	const broken = `{"request_id":"broken","query":"价格","inputs":{"城市":"上海"}}`
	failed := invoke(broken)
	if len(failed) != 2 || failed[1]["type"] != "run.failed" || failed[1]["data"].(map[string]any)["error_code"] != "run_failed" {
		t.Fatal("invalid graph must end with a failed stream")
	}
	// Replay the two terminal streams even after switching to a JSON-only graph.
	publish(echoRelease)
	if !reflect.DeepEqual(invoke(success), events) || !reflect.DeepEqual(invoke(broken), failed) {
		t.Fatal("replayed stream changed its identifiers, answer or failure")
	}
	call("POST", workflowPath, secret, json.RawMessage(strings.Replace(success, "上海", "苏州", 1)), 409)
}
