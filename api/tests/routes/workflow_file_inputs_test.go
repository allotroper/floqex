package routes_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/external"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/allotroper/floqex/api/tests/internal/chatimages"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func TestWorkflowFileParameters(t *testing.T) {
	previous := logger.Logger
	logger.Logger = zap.NewNop()
	t.Cleanup(func() { logger.Logger = previous })
	testWorkflowDatabases(t, func(t *testing.T, dialect gorm.Dialector) {
		ctx := chatimages.Context(t)
		router, db, owner, _ := externalRouterDB(t, dialect)
		stub := mockImageRPC(t, db)
		const app = "1900000000000000030"
		const base = "/workspace/" + apiWorkspace + "/apps/" + app
		const externalPath = agentsPath + "/" + app
		if err := db.Exec("INSERT INTO core_apps(id, workspace_id, name, mode) VALUES(?,?,?,?)", app, apiWorkspace, "输入参数", "workflow").Error; err != nil {
			t.Fatal(err)
		}
		_, publish := workflowRelease(t, app)
		const graph = `{"workflow":{"graph":{"nodes":[
            {"id":"aabbccdd","slug":"start","inputs":{"data":[{"name":"text","type":"string"},{"name":"contract","type":"file"},{"name":"sources","type":"array[file]"},{"name":"unused","type":"file"}]}},
            {"id":"contractReader","slug":"file_read","operation":"extract","attachment_source":{"node_id":"aabbccdd","field":"contract"}},
            {"id":"references","slug":"file_read","operation":"extract","attachment_source":{"node_id":"aabbccdd","field":"sources"}},
            {"id":"11112222","slug":"llm","user_prompt":"C[{{contractReader.text}}] R[{{references.text}}]{{contractReader.images}}","provider_config":{"provider_id":"40","model_id":"41"}},
            {"id":"bbbbbbbb","slug":"output_message","inputs":{"data":[{"name":"output","value":"{{11112222.answer}}"}]}}
        ],"edges":[]}}}`
		publish(graph)
		call := externalCalls(t, router)
		key := call("POST", keyPath, owner, gin.H{"name": "file-params", "scopes": []string{"agents:read", "agents:run", "runs:read"}, "app_ids": []string{app}}, 201)["secret"].(string)
		catalog := call("GET", agentsPath, key, nil, 200)["agents"].([]any)
		fields, ok := catalog[0].(map[string]any)["input_fields"].([]any)
		if !ok || len(fields) != 2 {
			t.Fatal("only reader-bound file inputs should be advertised")
		}
		for i, f := range fields {
			field := f.(map[string]any)
			if field["name"] != []string{"contract", "sources"}[i] || field["type"] != []string{"file", "array[file]"}[i] ||
				field["required"] != false || field["accepts_files"] != true || field["accepts_images"] != true {
				t.Fatalf("unexpected file input %v", field)
			}
		}
		send := func(path, actor, body string) *httptest.ResponseRecorder {
			req := httptest.NewRequestWithContext(ctx, "POST", path, strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+actor)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(&imageStreamRecorder{rec}, req)
			return rec
		}
		check := func(want string, ordinal int32) {
			t.Helper()
			if len(stub.calls) != 1 || len(stub.rounds) != 0 {
				t.Fatalf("expected one model call, got %d", len(stub.calls))
			}
			model := <-stub.calls
			if model.UserPrompt != want || ordinal == 0 && len(model.Images) != 0 || ordinal > 0 && (len(model.Images) != 1 || model.Images[0].Ordinal != ordinal) {
				t.Fatalf("file parameter scope lost, prompt=%q images=%d", model.UserPrompt, len(model.Images))
			}
		}
		for _, tc := range []struct{ origin, upload, run, actor string }{
			{"debug", "/v1" + base + "/attachments", "/v1" + base + "/workflows/draws/run", owner},
			{"plaza", "/v1" + base + "/attachments", "/v1/plaza" + base + "/run", owner},
			{"", externalPath + "/files", externalPath + "/runs", key},
		} {
			upload := func(text string) string {
				t.Helper()
				rec := postChatFile(t, ctx, router, tc.upload, tc.actor, tc.origin, text+".txt", []byte(text))
				var v struct{ Data attachments.View }
				if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &v) != nil || v.Data.FileID == "" {
					t.Fatalf("upload failed %d", rec.Code)
				}
				return v.Data.FileID
			}
			first, second, third := upload("one"), upload("two"), upload("three")
			run := func(body string) *httptest.ResponseRecorder { return send(tc.run, tc.actor, body) }
			for _, bad := range []string{
				`{"attachments":[{"type":"file","file_id":"ID"}]}`,
				`{"attachments":[{"type":"file","file_id":"ID","field":"unused"}]}`,
				`{"attachments":[{"type":"file","file_id":"ID","field":"contract"},{"type":"file","file_id":"OTHER","field":"contract"}]}`,
				`{"query":"bad","inputs":{"contract":"ID"}}`,
			} {
				rec := run(strings.NewReplacer("ID", first, "OTHER", second).Replace(bad))
				if rec.Code != 422 || len(stub.calls) != 0 {
					t.Fatalf("%s accepted an invalid field, HTTP %d, %s", tc.origin, rec.Code, rec.Body.String())
				}
			}
			body := fmt.Sprintf(`{"attachments":[{"type":"file","field":"sources","file_id":%q},{"type":"file","field":"contract","file_id":%q},{"type":"file","field":"sources","file_id":%q}]}`, first, second, third)
			if rec := run(body); rec.Code != 200 {
				t.Fatalf("%s HTTP %d, %s", tc.origin, rec.Code, rec.Body.String())
			}
			check("C[two] R[one\n\nthree]", 0)
			empty := `{"query":"empty"}`
			if tc.origin == "debug" {
				empty = `{"inputs":{"text":"empty"}}`
			}
			if rec := run(empty); rec.Code != 200 {
				t.Fatalf("empty inputs HTTP %d", rec.Code)
			}
			check("C[] R[]", 0)
			other := uploadChatImage(t, ctx, router, tc.upload, tc.actor, tc.origin)
			target := uploadChatImage(t, ctx, router, tc.upload, tc.actor, tc.origin)
			body = fmt.Sprintf(`{"attachments":[{"type":"image","field":"sources","file_id":%q},{"type":"image","field":"contract","file_id":%q}]}`, other, target)
			if rec := run(body); rec.Code != 200 {
				t.Fatalf("images HTTP %d", rec.Code)
			}
			check("C[] R[]", 2)
			if tc.origin != "" {
				continue
			}
			publish(strings.Replace(graph, `"slug":"start"`, `"slug":"start","async":true`, 1))
			queuedBody := fmt.Sprintf(`{"request_id":"named","attachments":[{"type":"file","field":"sources","file_id":%q}]}`, upload("queued"))
			queued := workflowResponse(t, run(queuedBody), 202)
			if rec := run(strings.Replace(queuedBody, "sources", "contract", 1)); rec.Code != 409 {
				t.Fatal("idempotency lost the selected parameter")
			}
			publish(echoRelease)
			if ok, err := external.ProcessWorkflow(ctx, db); !ok || err != nil {
				t.Fatal("async execution failed", err)
			}
			result := call("GET", externalPath+"/runs/"+queued["run_id"].(string), key, nil, 200)
			if result["status"] != "succeeded" {
				t.Fatal("async run failed")
			}
			check("C[] R[queued]", 0)
		}
	})
}
