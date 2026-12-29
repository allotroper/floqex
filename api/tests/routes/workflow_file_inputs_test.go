package routes_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/models/core_app_workflow"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/external"
	"github.com/allotroper/floqex/api/app/services/filepolicy"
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
		setVision := func(supportsVision bool) {
			t.Helper()
			var model core_provider_model.CoreProviderModel
			if err := db.Where("id=?", "41").Take(&model).Error; err != nil {
				t.Fatal(err)
			}
			model.ConfigsData["supports_vision"] = supportsVision
			if err := db.Save(&model).Error; err != nil {
				t.Fatal(err)
			}
		}
		setVision(false)
		const sourceText = "OCR from reference image"
		const contractText = "OCR from contract image"
		sourceImage, contractImage := chatimages.PNG(t, 1), chatimages.PNG(t, 2)
		var conversions atomic.Int32
		converter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/v1/convert/file" {
				http.Error(w, "unexpected conversion endpoint", http.StatusNotFound)
				return
			}
			original, _, err := r.FormFile("files")
			if err != nil {
				http.Error(w, "missing image part", http.StatusBadRequest)
				return
			}
			defer original.Close()
			body, err := io.ReadAll(original)
			if err != nil || r.FormValue("from_formats") != "image" || r.FormValue("do_ocr") != "true" {
				http.Error(w, "unexpected image data or metadata", http.StatusBadRequest)
				return
			}
			var text string
			switch {
			case bytes.Equal(body, sourceImage):
				text = sourceText
			case bytes.Equal(body, contractImage):
				text = contractText
			default:
				http.Error(w, "unexpected image fixture", http.StatusBadRequest)
				return
			}
			conversions.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(gin.H{"status": "success", "document": gin.H{"md_content": text}})
		}))
		t.Cleanup(converter.Close)
		t.Setenv("APPENV_DEEPCORE.DOCLING_URL", converter.URL)
		const app = "1900000000000000030"
		const base = "/workspace/" + apiWorkspace + "/apps/" + app
		const externalPath = agentsPath + "/" + app
		if err := db.Exec("INSERT INTO core_apps(id, workspace_id, name, mode) VALUES(?,?,?,?)", app, apiWorkspace, "输入参数", "workflow").Error; err != nil {
			t.Fatal(err)
		}
		save, publish := workflowRelease(t, app)
		const controlEdges = `[{"from_node_id":"aabbccdd","to_node_id":"contractReader"},{"from_node_id":"contractReader","to_node_id":"references"}]`
		const graph = `{"workflow":{"graph":{"nodes":[
            {"id":"aabbccdd","slug":"start","inputs":{"data":[{"name":"text","type":"string"},{"name":"contract","type":"file"},{"name":"sources","type":"array[file]"},{"name":"unused","type":"file"}]}},
            {"id":"contractReader","slug":"file_read","operation":"extract","text_only_output":true,"include_images":true,"attachment_source":{"node_id":"aabbccdd","field":"contract"}},
            {"id":"references","slug":"file_read","operation":"extract","text_only_output":true,"include_images":true,"attachment_source":{"node_id":"aabbccdd","field":"sources"}},
            {"id":"11112222","slug":"llm","user_prompt":"C[{{contractReader.text}}] R[{{references.text}}]","provider_config":{"provider_id":"40","model_id":"41"}},
            {"id":"bbbbbbbb","slug":"output_message","inputs":{"data":[{"name":"output","value":"{{11112222.answer}}"}]}}
        ],"edges":` + controlEdges + `}}}`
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
		t.Run("attachment sources must be connected", func(t *testing.T) {
			const draws = "/v1" + base + "/workflows/draws"
			unlinked := strings.Replace(graph, controlEdges, `[{"from_node_id":"aabbccdd","to_node_id":"contractReader"},{"from_node_id":"references","to_node_id":"contractReader"}]`, 1)
			var payload struct {
				Workflow struct{ Graph json.RawMessage }
			}
			if err := json.Unmarshal([]byte(unlinked), &payload); err != nil {
				t.Fatal(err)
			}
			draft := core_app_workflow.GetMulti(map[string]any{"app_id": app, "workspace_id": apiWorkspace})
			if rec := send(draws, owner, `{"graph":`+string(payload.Workflow.Graph)+`}`); rec.Code != 422 ||
				!strings.Contains(rec.Body.String(), "附件来源未连接") {
				t.Fatalf("saving disconnected source returned HTTP %d, %s", rec.Code, rec.Body.String())
			}
			after := core_app_workflow.GetMulti(map[string]any{"app_id": app, "workspace_id": apiWorkspace})
			if draft.Graph == nil || after.Graph == nil || string(*after.Graph) != string(*draft.Graph) {
				t.Fatal("rejected save changed the saved graph")
			}
			// Simulate a disconnected draft persisted before control edges were required.
			t.Cleanup(func() {
				if err := save(graph); err != nil {
					t.Error(err)
				}
			})
			if err := json.Unmarshal(payload.Workflow.Graph, draft.GraphData); err != nil {
				t.Fatal(err)
			}
			if err := db.Save(&draft).Error; err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{draws + "/run", "/v1" + base + "/release"} {
				if rec := send(path, owner, `{"inputs":{"text":"disconnected"}}`); rec.Code != 422 ||
					!strings.Contains(rec.Body.String(), "附件来源未连接") {
					t.Fatalf("%s returned HTTP %d, %s", path, rec.Code, rec.Body.String())
				}
			}
		})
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
		t.Run("published snapshots can still bind legacy attachment sources", func(t *testing.T) {
			setVision(true)
			t.Cleanup(func() { setVision(false) })
			var release core_app_release.CoreAppRelease
			if err := db.Where("app_id=? AND workspace_id=?", app, apiWorkspace).Take(&release).Error; err != nil {
				t.Fatal(err)
			}
			original := release
			t.Cleanup(func() {
				if err := db.Save(&original).Error; err != nil {
					t.Error(err)
				}
			})
			legacySnapshot := json.RawMessage(strings.NewReplacer(
				controlEdges, "[]",
				`"text_only_output":true,`, "",
				"R[{{references.text}}]", "R[{{references.text}}]{{contractReader.images}}",
			).Replace(graph))
			release.OverrideConfigs = &legacySnapshot
			if err := db.Save(&release).Error; err != nil {
				t.Fatal(err)
			}
			image := uploadChatImage(t, ctx, router, externalPath+"/files", key, "")
			body := fmt.Sprintf(`{"query":"legacy","attachments":[{"type":"image","field":"contract","file_id":%q}]}`, image)
			if rec := send(externalPath+"/runs", key, body); rec.Code != 200 {
				t.Fatalf("running published snapshot without attachment edges returned HTTP %d, %s", rec.Code, rec.Body.String())
			}
			check("C[] R[]", 1)
			if conversions.Load() != 0 {
				t.Fatal("legacy image delivery unexpectedly used OCR")
			}
		})
		t.Run("chained readers receive only the upstream selected files", func(t *testing.T) {
			const chained = `{"workflow":{"graph":{"nodes":[
				{"id":"aabbccdd","slug":"start","inputs":{"data":[{"name":"contract","type":"file"},{"name":"sources","type":"array[file]"}]}},
				{"id":"selector","slug":"file_read","operation":"read","attachment_source":{"node_id":"aabbccdd","field":"sources"},
				 "inputs":{"data":[{"name":"ordinal","type":"int","value":2}]}},
				{"id":"forwarder","slug":"file_read","operation":"list","attachment_source":{"node_id":"selector","field":"files"}},
				{"id":"references","slug":"file_read","operation":"extract","text_only_output":true,"include_images":true,
				 "attachment_source":{"node_id":"forwarder","field":"files"}},
				{"id":"contractReader","slug":"file_read","operation":"extract","text_only_output":true,"include_images":false,
				 "attachment_source":{"node_id":"aabbccdd","field":"contract"}},
				{"id":"11112222","slug":"llm","user_prompt":"C[{{contractReader.text}}] R[{{references.text}}]","provider_config":{"provider_id":"40","model_id":"41"}},
				{"id":"bbbbbbbb","slug":"output_message","inputs":{"data":[{"name":"output","value":"{{11112222.answer}}"}]}}
			],"edges":[{"from_node_id":"aabbccdd","to_node_id":"selector"},{"from_node_id":"selector","to_node_id":"forwarder"},
				{"from_node_id":"forwarder","to_node_id":"references"},{"from_node_id":"aabbccdd","to_node_id":"contractReader"}]}}}`
			t.Cleanup(func() { publish(graph) })
			publish(chained)
			for _, rejected := range []string{
				strings.Replace(chained, `"node_id":"forwarder","field":"files"`, `"node_id":"forwarder","field":"text"`, 1),
				strings.Replace(chained, `"id":"forwarder","slug":"file_read","operation":"list","attachment_source":{"node_id":"selector","field":"files"}`,
					`"id":"forwarder","slug":"code","outputs":{"data":[{"name":"files","type":"array[file]"}]}`, 1),
			} {
				if err := save(rejected); err == nil || !strings.Contains(err.Error(), "files 字段") {
					t.Fatalf("invalid file output accepted: %v", err)
				}
			}
			upload := func(text string) string {
				t.Helper()
				rec := postChatFile(t, ctx, router, externalPath+"/files", key, "", text+".txt", []byte(text))
				var v struct{ Data attachments.View }
				if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &v) != nil || v.Data.FileID == "" {
					t.Fatalf("upload failed HTTP %d", rec.Code)
				}
				return v.Data.FileID
			}
			body := fmt.Sprintf(`{"attachments":[{"type":"file","field":"contract","file_id":%q},{"type":"file","field":"sources","file_id":%q},{"type":"file","field":"sources","file_id":%q}]}`,
				upload("contract"), upload("authorized"), upload("omitted"))
			if rec := send(externalPath+"/runs", key, body); rec.Code != 200 {
				t.Fatalf("chained read returned HTTP %d, %s", rec.Code, rec.Body.String())
			}
			check("C[contract] R[authorized]", 0)
			body = fmt.Sprintf(`{"attachments":[{"type":"file","field":"contract","file_id":%q}]}`, upload("isolated"))
			if rec := send(externalPath+"/runs", key, body); rec.Code != 200 {
				t.Fatalf("empty chained read returned HTTP %d, %s", rec.Code, rec.Body.String())
			}
			check("C[isolated] R[]", 0)
			if conversions.Load() != 0 {
				t.Fatal("file-only upstream reference unexpectedly invoked OCR")
			}
		})
		policy, err := filepolicy.System(db)
		if err != nil {
			t.Fatal(err)
		}
		policy.FileLimits.MaxFiles = 6
		if _, err := filepolicy.SaveSystem(db, policy); err != nil {
			t.Fatal(err)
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
			if rec := run(body); rec.Code != 200 || len(stub.calls) == 0 {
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
			uploadImage := func(name string, image []byte) string {
				t.Helper()
				rec := postChatFile(t, ctx, router, tc.upload, tc.actor, tc.origin, name, image)
				var v struct{ Data attachments.View }
				if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil || v.Data.FileID == "" || v.Data.Type != "image" {
					t.Fatalf("image upload failed HTTP %d, %s", rec.Code, rec.Body.String())
				}
				return v.Data.FileID
			}
			beforeOCR := conversions.Load()
			other := uploadImage("reference.png", sourceImage)
			target := uploadImage("contract.png", contractImage)
			if conversions.Load() != beforeOCR {
				t.Fatal("upload unexpectedly ran OCR")
			}
			before, after := upload("before image"), upload("after image")
			body = fmt.Sprintf(`{"attachments":[{"type":"file","field":"sources","file_id":%q},{"type":"image","field":"sources","file_id":%q},{"type":"image","field":"contract","file_id":%q},{"type":"file","field":"sources","file_id":%q}]}`, before, other, target, after)
			if rec := run(body); rec.Code != 200 {
				t.Fatalf("images HTTP %d", rec.Code)
			}
			check("C["+contractText+"] R[before image\n\n"+sourceText+"\n\nafter image]", 0)
			if conversions.Load() != beforeOCR+2 {
				t.Fatalf("expected one OCR request per named input, got %d", conversions.Load()-beforeOCR)
			}
			var largeBatch attachments.Inputs
			var expected []string
			for i := 1; i <= 5; i++ {
				text := fmt.Sprintf("document %d", i)
				largeBatch = append(largeBatch, attachments.Input{Type: "file", FileID: upload(text), Field: "sources"})
				expected = append(expected, text)
			}
			largeBatch = append(largeBatch, attachments.Input{Type: "image", FileID: uploadImage("sixth.png", sourceImage), Field: "sources"})
			marshal := func(in attachments.Inputs) string {
				t.Helper()
				data, err := json.Marshal(map[string]any{"attachments": in})
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
			seventh := attachments.Input{Type: "file", FileID: upload("seventh"), Field: "sources"}
			if rec := run(marshal(append(largeBatch, seventh))); rec.Code != http.StatusRequestEntityTooLarge || len(stub.calls) != 0 {
				t.Fatalf("%s did not reject a seventh attachment before inference, HTTP %d", tc.origin, rec.Code)
			}
			if rec := run(marshal(largeBatch)); rec.Code != http.StatusOK {
				t.Fatalf("%s declined six configured attachments, HTTP %d, %s", tc.origin, rec.Code, rec.Body.String())
			}
			check("C[] R["+strings.Join(append(expected, sourceText), "\n\n")+"]", 0)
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
