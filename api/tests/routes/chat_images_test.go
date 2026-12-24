package routes_test

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_provider"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	chat "github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/external"
	"github.com/allotroper/floqex/api/app/services/filepolicy"
	"github.com/allotroper/floqex/api/app/services/plaza"
	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
	rpc "github.com/allotroper/floqex/api/library/grpc"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/allotroper/floqex/api/tests/internal/chatimages"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"gorm.io/gorm"
)

type imageRPC struct {
	pb.UnimplementedInferenceServiceServer
	calls chan *pb.ChatGenerateWorkerRequest
}

func (s *imageRPC) ChatGenerateStreamWorkerV2(r *pb.ChatGenerateWorkerRequest, stream pb.InferenceService_ChatGenerateStreamWorkerV2Server) error {
	s.calls <- r
	return stream.Send(&pb.ChatGenerateWorkerResponse{Answer: "compared", Done: true})
}

func mockImageRPC(t *testing.T, db *gorm.DB) *imageRPC {
	t.Helper()
	p := core_provider.CoreProvider{BaseModel: models.BaseModel{ID: "40"}, WorkspaceId: apiWorkspace, ProviderName: "openai", IsAvailable: true, SecretConfigData: map[string]any{"host": "https://gateway.invalid/v1", "secret_key": "test-only"}}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	m := core_provider_model.CoreProviderModel{BaseModel: models.BaseModel{ID: "41"}, ProviderId: p.ID, ModelType: "llm", ModelName: "test-model", IsAvailable: true, ConfigsData: map[string]any{"supports_vision": true}}
	if err := db.Create(&m).Error; err != nil {
		t.Fatal(err)
	}
	stub := &imageRPC{calls: make(chan *pb.ChatGenerateWorkerRequest, 16)}
	server := grpc.NewServer(grpc.WaitForHandlers(true))
	pb.RegisterInferenceServiceServer(server, stub)
	listener := bufconn.Listen(1 << 20)
	stopped := make(chan struct{})
	go func() { defer close(stopped); _ = server.Serve(listener) }()
	t.Cleanup(func() { server.Stop(); listener.Close(); <-stopped })
	conn, err := grpc.NewClient("passthrough:///inference", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	prev := rpc.Connection
	rpc.Connection = conn
	t.Cleanup(func() { conn.Close(); rpc.Connection = prev })
	return stub
}

func postChatImage(t *testing.T, ctx context.Context, router http.Handler, path, token, origin string) *httptest.ResponseRecorder {
	t.Helper()
	return postChatFile(t, ctx, router, path, token, origin, "capture.png", chatimages.PNG(t, 1))
}

func postChatFile(t *testing.T, ctx context.Context, router http.Handler, path, token, origin, name string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	var data bytes.Buffer
	form := multipart.NewWriter(&data)
	if origin != "" {
		if err := form.WriteField("origin", origin); err != nil {
			t.Fatal(err)
		}
	}
	part, err := form.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write(body); err != nil {
		t.Fatal(err)
	}
	if err = form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(ctx, "POST", path, &data)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func uploadChatImage(t *testing.T, ctx context.Context, router http.Handler, path, token, origin string) string {
	t.Helper()
	rec := postChatImage(t, ctx, router, path, token, origin)
	var res struct{ Data attachments.View }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &res) != nil || res.Data.FileID == "" || res.Data.Expired || res.Data.Width != 1 {
		t.Fatalf("upload failed HTTP %d", rec.Code)
	}
	return res.Data.FileID
}

func TestChatImageAdminSwitch(t *testing.T) {
	testWorkflowDatabases(t, func(t *testing.T, dialect gorm.Dialector) {
		ctx := chatimages.Context(t)
		// Keep the startup fallback disabled throughout the test. Only writes to
		// the platform settings may change admission on this running router.
		t.Setenv("CHAT_IMAGES_ENABLED", "false")
		t.Setenv("APPENV_CHAT_IMAGES_ENABLED", "false")
		t.Setenv("APPENV_CHAT_IMAGES_WORKSPACES", "")
		router, db, owner, member := externalRouterDB(t, dialect)
		stub := mockImageRPC(t, db)
		_, publish := workflowRelease(t, "30")
		release := strings.Replace(imageRelease, `"slug":"start"`, `"slug":"start","async":true`, 1)
		publish(strings.Replace(release, `"slug":"llm"`, `"slug":"llm","receive_documents":true`, 1))
		call := externalCalls(t, router)
		key := call("POST", keyPath, owner, gin.H{"name": "images", "scopes": []string{"agents:read", "agents:run", "runs:read"}, "app_ids": []string{"30"}}, 201)["secret"].(string)
		const other = "1900000000000000002"
		const workspaceSettings = "/v1/workspace/" + apiWorkspace + "/storage/settings"
		const workspaceUpload = "/v1/workspace/" + apiWorkspace + "/apps/30/attachments"
		const externalUpload = agentsPath + "/30/files"
		update := func(enabled bool, ids []string) {
			t.Helper()
			settings, err := filepolicy.System(db)
			if err != nil {
				t.Fatal(err)
			}
			settings.ChatImagesEnabled, settings.ChatImagesWorkspaces = &enabled, ids
			if _, err = filepolicy.SaveSystem(db, settings); err != nil {
				t.Fatal(err)
			}
			current, err := filepolicy.System(db)
			if err != nil || current.Revision != settings.Revision+1 || current.ChatImagesSource != "admin" ||
				current.ChatImagesEnabled == nil || *current.ChatImagesEnabled != enabled ||
				current.ChatImagesWorkspaces == nil || !slices.Equal(current.ChatImagesWorkspaces, ids) {
				t.Fatal("image policy did not persist", err)
			}
			if current.AllowsImages(other) != (enabled && (len(ids) == 0 || slices.Contains(ids, other))) {
				t.Fatal("workspace restriction was not applied to the other workspace")
			}
		}
		check := func(want bool) {
			t.Helper()
			settings := call("GET", workspaceSettings, member, nil, 200)
			if settings["chat_images_enabled"] != want || settings["can_edit"] != false || settings["chat_images_workspaces"] != nil || settings["chat_images_source"] != nil {
				t.Fatalf("member settings must expose only effective image access=%t", want)
			}
			agents := call("GET", agentsPath, key, nil, 200)["agents"].([]any)
			if len(agents) != 1 {
				t.Fatal("image switch changed application access")
			}
			agent := agents[0].(map[string]any)
			if agent["accepts_documents"] != nil || (agent["accepts_images"] == true) != want || (agent["image_limits"] != nil) != want {
				t.Fatalf("external catalog did not reflect image access=%t", want)
			}
			req := httptest.NewRequestWithContext(ctx, "GET", "/v1/plaza/workspace/"+apiWorkspace+"/apps/released", nil)
			req.Header.Set("Authorization", "Bearer "+member)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			var envelope struct {
				Data struct{ Apps []plaza.ReleasedAppRow }
			}
			if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &envelope) != nil {
				t.Fatalf("workspace catalog unavailable: HTTP %d", rec.Code)
			}
			apps := envelope.Data.Apps
			i := slices.IndexFunc(apps, func(a plaza.ReleasedAppRow) bool { return a.AppId == "30" })
			if i < 0 || apps[i].ChatImagesEnabled != want || apps[i].AcceptsDocuments != want || apps[i].AcceptsImages != want || (apps[i].ImageLimits != nil) != want {
				t.Fatalf("workspace catalog did not reflect image access=%t", want)
			}
			if !want {
				if rec := postChatFile(t, ctx, router, workspaceUpload, member, "plaza", "document.txt", []byte("test")); rec.Code != http.StatusNotFound {
					t.Fatalf("disabled document upload returned %d", rec.Code)
				}
				if rec := postChatImage(t, ctx, router, workspaceUpload, member, "plaza"); rec.Code != http.StatusNotFound {
					t.Fatalf("disabled workspace upload returned %d", rec.Code)
				}
				if rec := postChatImage(t, ctx, router, externalUpload, key, ""); rec.Code != http.StatusNotFound {
					t.Fatalf("disabled external upload returned %d", rec.Code)
				}
			}
		}
		check(false)
		update(true, []string{})
		check(true)
		if rec := postChatImage(t, ctx, router, strings.Replace(workspaceUpload, apiWorkspace, other, 1), member, "plaza"); rec.Code != http.StatusForbidden {
			t.Fatalf("image enablement changed membership checks: %d", rec.Code)
		}
		privateFile := uploadChatImage(t, ctx, router, workspaceUpload, member, "plaza")
		if rec := postChatFile(t, ctx, router, workspaceUpload, member, "plaza", "document.txt", []byte("test")); rec.Code != http.StatusOK {
			t.Fatalf("enabled document upload returned %d", rec.Code)
		}
		if rec := postWorkflow(ctx, router, key, `{"request_id":"document","attachments":[{"type":"document","file_id":"not-for-api"}]}`); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("external API did not reject document type, HTTP %d", rec.Code)
		}
		data := func(id, file string) string {
			return fmt.Sprintf(`{"request_id":%q,"attachments":[{"type":"image","file_id":%q}]}`, id, file)
		}
		file := uploadChatImage(t, ctx, router, externalUpload, key, "")
		body := data("switch", file)
		update(true, []string{other})
		check(false)
		// Local file-policy administrators cannot turn a platform-only feature on.
		settings := call("GET", workspaceSettings, owner, nil, 200)
		call("PUT", workspaceSettings, owner, gin.H{
			"revision": settings["revision"], "system_revision": settings["system_revision"], "inherit": true,
			"chat_images_enabled": true, "chat_images_workspaces": []string{},
		}, http.StatusForbidden)
		if rec := postWorkflow(ctx, router, key, body); rec.Code != http.StatusNotFound {
			t.Fatalf("unlisted workspace admitted an existing upload: %d", rec.Code)
		}
		update(true, []string{apiWorkspace})
		check(true)
		if rec := postWorkflow(ctx, router, key, data("private", privateFile)); rec.Code != http.StatusNotFound {
			t.Fatalf("key could use a member's upload: %d", rec.Code)
		}
		fresh := uploadChatImage(t, ctx, router, externalUpload, key, "")
		queued := workflowResponse(t, postWorkflow(ctx, router, key, body), 202)
		update(false, []string{})
		check(false)
		if rec := postWorkflow(ctx, router, key, data("fresh", fresh)); rec.Code != http.StatusNotFound {
			t.Fatalf("global switch did not block a fresh request: %d", rec.Code)
		}
		replay := func(status string) {
			t.Helper()
			got := workflowResponse(t, postWorkflow(ctx, router, key, body), 202)
			if got["run_id"] != queued["run_id"] || got["conversation_id"] != queued["conversation_id"] || got["status"] != status || got["answer"] != nil && got["answer"] != "" {
				t.Fatal("disabled switch changed an existing receipt or exposed the result")
			}
		}
		replay("queued")
		if ok, err := external.ProcessWorkflow(ctx, db); err != nil || !ok || len(stub.calls) != 1 {
			t.Fatal("accepted workflow did not finish after disablement", err)
		}
		if r := <-stub.calls; len(r.Images) != 1 || !bytes.Equal(r.Images[0].Data, chatimages.PNG(t, 1)) {
			t.Fatal("accepted workflow lost its image")
		}
		replay("succeeded")
		answer := call("GET", workflowPath+"/"+queued["run_id"].(string), key, nil, 200)
		if answer["status"] != "succeeded" || answer["answer"] != "compared" {
			t.Fatal("accepted answer was not available")
		}
		if ok, err := external.ProcessWorkflow(ctx, db); err != nil || ok || len(stub.calls) != 0 {
			t.Fatal("replay or denied admission scheduled another model call", err)
		}
	})
}

const imageRelease = `{"workflow":{"graph":{"nodes":[
 {"id":"aabbccdd","slug":"start"},
 {"id":"11112222","slug":"llm","vision":{"enable":true,"source":"turn.attachments"},"user_prompt":"{{aabbccdd.text}}","provider_config":{"provider_id":"40","model_id":"41"}},
 {"id":"bbbbbbbb","slug":"output_message","inputs":{"data":[{"name":"output","value":"{{11112222.answer}}"}]}}
 ],"edges":[{"from_node_id":"aabbccdd","to_node_id":"11112222"},{"from_node_id":"11112222","to_node_id":"bbbbbbbb"}]}}}`

func TestExternalImageRuns(t *testing.T) {
	testWorkflowDatabases(t, func(t *testing.T, dialect gorm.Dialector) {
		router, db, owner, _ := externalRouterDB(t, dialect)
		stub := mockImageRPC(t, db)
		_, publish := workflowRelease(t, "30")
		publish(imageRelease)
		call := externalCalls(t, router)
		issue := func(name string) string {
			return call("POST", keyPath, owner, gin.H{"name": name, "scopes": []string{"agents:read", "agents:run", "runs:read"}, "app_ids": []string{"30"}}, 201)["secret"].(string)
		}
		key, other := issue("images"), issue("other")
		var downloads atomic.Int32
		body := chatimages.PNG(t, 2)
		remote := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			downloads.Add(1)
			if r.Header.Get("Authorization") != "" || r.Host != "example.com" {
				t.Error("unsafe headers")
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(body)
		}))
		defer remote.Close()
		pool := x509.NewCertPool()
		pool.AddCert(remote.Certificate())
		ctx := chatimages.WithNetwork(t, mcpclient.Network{
			RootCAs: pool,
			LookupNetIP: func(context.Context, string, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
			},
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				if addr != "93.184.216.34:443" {
					t.Error("dial did not pin the approved IP")
				}
				return (&net.Dialer{}).DialContext(ctx, network, remote.Listener.Addr().String())
			}})
		upload := func() string { return uploadChatImage(t, ctx, router, agentsPath+"/30/files", key, "") }
		catalog := call("GET", agentsPath, key, nil, 200)["agents"].([]any)
		if len(catalog) != 1 || catalog[0].(map[string]any)["accepts_images"] != true || catalog[0].(map[string]any)["image_limits"].(map[string]any)["max_images"] != float64(attachments.MaxImages) {
			t.Fatal("missing catalog capability")
		}
		file := upload()
		const ref = `{"type":"image","url":"https://example.com/after.png?signature=synthetic"}`
		data := fmt.Sprintf(`{"request_id":"compare","attachments":[{"type":"image","file_id":%q},%s]}`, file, ref)
		for _, bad := range []string{`null`, `[]`, `[{"type":"image","file_id":"x","url":"https://example.com/"}]`, `[{"type":"image","url":"data:image/png;base64,a"}]`} {
			if rec := postWorkflow(ctx, router, key, `{"attachments":`+bad+`}`); rec.Code != 422 {
				t.Fatal("invalid attachments", rec.Code)
			}
		}
		if rec := postWorkflow(ctx, router, other, data); rec.Code != 404 {
			t.Fatal("cross-key", rec.Code)
		}
		check := func(n int) {
			t.Helper()
			select {
			case req := <-stub.calls:
				if req.UserPrompt != "" || len(req.Images) != n || !bytes.Equal(req.Images[0].Data, chatimages.PNG(t, 1)) || n > 1 && !bytes.Equal(req.Images[1].Data, body) {
					t.Fatal("image-only RPC order/content")
				}
			default:
				t.Fatal("missing model request")
			}
		}
		out := workflowResponse(t, postWorkflow(ctx, router, key, data), 200)
		if out["answer"] != "compared" {
			t.Fatal("model answer missing")
		}
		check(2)
		remote.Close()
		replay := workflowResponse(t, postWorkflow(ctx, router, key, data), 200)
		if replay["run_id"] != out["run_id"] || downloads.Load() != 1 || len(stub.calls) != 0 {
			t.Fatal("replayed or reloaded image")
		}
		if rec := postWorkflow(ctx, router, key, strings.Replace(data, "synthetic", "changed", 1)); rec.Code != 409 {
			t.Fatal("changed URL replay", rec.Code)
		}
		publish(strings.Replace(imageRelease, `"slug":"start"`, `"slug":"start","async":true`, 1))
		data = fmt.Sprintf(`{"attachments":[{"type":"image","file_id":%q}]}`, upload())
		queued := workflowResponse(t, postWorkflow(ctx, router, key, data), 202)
		if len(stub.calls) != 0 {
			t.Fatal("synchronous execution of async request")
		}
		if ok, err := external.ProcessWorkflow(ctx, db); err != nil || !ok {
			t.Fatal("failed to process", err)
		}
		check(1)
		answer := call("GET", workflowPath+"/"+queued["run_id"].(string), key, nil, 200)
		if answer["status"] != "succeeded" || answer["answer"] != "compared" {
			t.Fatal("async did not deliver")
		}
	})
}

type imageStreamRecorder struct{ *httptest.ResponseRecorder }

func (*imageStreamRecorder) CloseNotify() <-chan bool { return nil }

func TestWorkspaceImageRuns(t *testing.T) {
	previous := logger.Logger
	logger.Logger = zap.NewNop()
	t.Cleanup(func() { logger.Logger = previous })
	testWorkflowDatabases(t, func(t *testing.T, dialect gorm.Dialector) {
		router, db, owner, _ := externalRouterDB(t, dialect)
		stub := mockImageRPC(t, db)
		const app = "1900000000000000030"
		const base = "/workspace/" + apiWorkspace + "/apps/" + app
		if err := db.Exec("INSERT INTO core_apps(id, workspace_id, name, mode) VALUES(?,?,?,?)", app, apiWorkspace, "图像测试", "workflow").Error; err != nil {
			t.Fatal(err)
		}
		_, publish := workflowRelease(t, app)
		publish(imageRelease)
		ctx := chatimages.Context(t)
		run := func(path, data string) *httptest.ResponseRecorder {
			req := httptest.NewRequestWithContext(ctx, "POST", path, strings.NewReader(data))
			req.Header.Set("Authorization", "Bearer "+owner)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(&imageStreamRecorder{rec}, req)
			return rec
		}
		for _, tt := range []struct{ origin, path string }{{"debug", "/v1" + base + "/workflows/draws/run"}, {"plaza", "/v1/plaza" + base + "/run"}} {
			file := uploadChatImage(t, ctx, router, "/v1"+base+"/attachments", owner, tt.origin)
			rec := run(tt.path, fmt.Sprintf(`{"attachments":[{"type":"image","file_id":%q}]}`, file))
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "compared") || strings.Contains(rec.Body.String(), file) {
				t.Fatalf("%s response %d %.500s", tt.origin, rec.Code, rec.Body.String())
			}
			select {
			case r := <-stub.calls:
				if len(r.Images) != 1 || r.UserPrompt != "" || !bytes.Equal(r.Images[0].Data, chatimages.PNG(t, 1)) {
					t.Error("wrong image request")
				}
			default:
				t.Fatal("missing image request")
			}
		}
		var conversation string
		if err := db.Table("plaza_chat_conversations").Where("app_id = ?", app).Select("id").Take(&conversation).Error; err != nil {
			t.Fatal(err)
		}
		conv, rows, _, err := plaza.GetPlazaConversationMessages(apiWorkspace, app, conversation, "20", "", 30)
		if err != nil || len(rows) != 2 || !bytes.Contains(rows[0].Attachments, []byte("file_id")) || len(rows[1].Attachments) > 2 || conv.Inputs != nil && bytes.Contains(*conv.Inputs, []byte("file_id")) {
			t.Fatalf("invalid conversation projection %v %d", err, len(rows))
		}
		if rec := run("/v1/plaza"+base+"/run", `{"query":" "}`); rec.Code == 200 {
			t.Fatal("empty input accepted")
		}
		const debugPath = "/v1" + base + "/workflows/draws/run"
		if rec := run(debugPath, `{"inputs":{},"attachments":null}`); rec.Code != 422 {
			t.Fatal("malformed attachments", rec.Code)
		}
		publish(strings.Replace(imageRelease, `"slug":"start"`, `"slug":"start","inputs":{"data":[{"name":"text","type":"string","required":true},{"name":"batch","type":"string","required":true}]}`, 1))
		for _, tt := range []struct{ origin, path string }{{"debug", debugPath}, {"plaza", "/v1/plaza" + base + "/run"}} {
			file := uploadChatImage(t, ctx, router, "/v1"+base+"/attachments", owner, tt.origin)
			data := fmt.Sprintf(`{"attachments":[{"type":"image","file_id":%q}]}`, file)
			if rec := run(tt.path, data); rec.Code != 422 || !strings.Contains(rec.Body.String(), "batch") {
				t.Fatal("required input skipped", tt.origin, rec.Code)
			}
			if rec := run(tt.path, strings.Replace(data, "{", `{"inputs":{"batch":"sample"},`, 1)); rec.Code != 200 || !strings.Contains(rec.Body.String(), "compared") {
				t.Fatal("valid retry", tt.origin, rec.Code)
			}
		}
		if len(stub.calls) != 2 {
			t.Error("invalid request reached model")
		}
		// Simulate losing the assistant insert after linking the user's image.
		// Do not acknowledge a partial turn to SSE readers.

		countMessages := func() int64 {
			var n int64
			if err := db.Model(&chat.PlazaChatMessage{}).Count(&n).Error; err != nil {
				t.Fatal(err)
			}
			return n
		}
		baseline := countMessages()
		if err := db.Callback().Create().Before("gorm:create").Register("test:fail_assistant", func(tx *gorm.DB) {
			if m, ok := tx.Statement.Dest.(*chat.PlazaChatMessage); ok && m.Role == chat.RoleAssistant {
				tx.AddError(fmt.Errorf("synthetic private storage failure"))
			}
		}); err != nil {
			t.Fatal(err)
		}
		f := uploadChatImage(t, ctx, router, "/v1"+base+"/attachments", owner, "plaza")
		rec := run("/v1/plaza"+base+"/run", fmt.Sprintf(`{"attachments":[{"type":"image","file_id":%q}],"inputs":{"batch":"sample"}}`, f))
		body := rec.Body.String()
		if strings.Count(body, "workflow_finished") != 1 || !strings.Contains(body, "会话保存失败") || strings.Contains(body, "synthetic private") || countMessages() != baseline {
			t.Fatal("partial turn exposed or committed")
		}

	})
}

func TestPlazaDocumentRuns(t *testing.T) {
	previous := logger.Logger
	logger.Logger = zap.NewNop()
	t.Cleanup(func() { logger.Logger = previous })
	testWorkflowDatabases(t, func(t *testing.T, dialect gorm.Dialector) {
		ctx := chatimages.Context(t)
		router, db, owner, member := externalRouterDB(t, dialect)
		stub := mockImageRPC(t, db)
		const app = "1900000000000000030"
		const base = "/workspace/" + apiWorkspace + "/apps/" + app
		const files = "/v1" + base + "/attachments"
		const ask = "/v1/plaza" + base + "/run"
		const marker = "plaza-private {{aabbccdd.text}}"
		if err := db.Exec("INSERT INTO core_apps(id, workspace_id, name, mode) VALUES(?,?,?,?)", app, apiWorkspace, "附件测试", "workflow").Error; err != nil {
			t.Fatal(err)
		}
		_, publish := workflowRelease(t, app)
		publish(imageRelease)
		upload := postChatFile(t, ctx, router, files, owner, "plaza", "report.txt", []byte(marker))
		var result struct{ Data attachments.View }
		if upload.Code != 200 || json.Unmarshal(upload.Body.Bytes(), &result) != nil || result.Data.Type != "document" || result.Data.TextBytes != len(marker) || strings.Contains(upload.Body.String(), marker) {
			t.Fatal("upload", upload.Code)
		}
		doc := result.Data.FileID
		image := uploadChatImage(t, ctx, router, files, owner, "plaza")
		mixed := fmt.Sprintf(`{"attachments":[{"type":"document","file_id":%q},{"type":"image","file_id":%q}]}`, doc, image)
		run := func(path, data string) *httptest.ResponseRecorder {
			req := httptest.NewRequestWithContext(ctx, "POST", path, strings.NewReader(data))
			req.Header.Set("Authorization", "Bearer "+owner)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(&imageStreamRecorder{rec}, req)
			return rec
		}
		for _, path := range []string{ask, "/v1" + base + "/workflows/draws/run"} {
			if rec := run(path, mixed); rec.Code != 422 || !strings.Contains(rec.Body.String(), "文档") {
				t.Fatalf("unconfigured or debug accepted: %s %d", path, rec.Code)
			}
		}
		if len(stub.calls) > 0 {
			t.Fatal("invalid attachment reached inference")
		}
		publish(strings.Replace(imageRelease, `"slug":"llm"`, `"slug":"llm","receive_documents":true`, 1))
		list, err := plaza.ListReleasedApps(apiWorkspace)
		if err != nil || !slices.ContainsFunc(list, func(row plaza.ReleasedAppRow) bool {
			return row.AppId == app && row.AcceptsImages && row.AcceptsDocuments && row.ChatImagesEnabled
		}) {
			t.Fatal("missing publication capability", err)
		}
		rec := run(ask, mixed)
		if body := rec.Body.String(); rec.Code != 200 || !strings.Contains(body, "compared") || strings.Contains(body, marker) || strings.Contains(body, doc) {
			t.Fatalf("unexpected stream, HTTP %d", rec.Code)
		}
		select {
		case r := <-stub.calls:
			if len(r.Images) != 1 || r.Images[0].Ordinal != 2 || !bytes.Equal(r.Images[0].Data, chatimages.PNG(t, 1)) || !strings.Contains(r.UserPrompt, marker) || strings.Contains(r.SystemPrompt, marker) || strings.Contains(r.UserPrompt, doc) {
				t.Fatal("invalid document text, scope, or image ordinal")
			}
		default:
			t.Fatal("missing mixed inference")
		}
		var conversation string
		if err := db.Table("plaza_chat_conversations").Where("app_id = ?", app).Select("id").Take(&conversation).Error; err != nil {
			t.Fatal(err)
		}
		conv, rows, _, err := plaza.GetPlazaConversationMessages(apiWorkspace, app, conversation, "20", "", 30)
		var views []attachments.View
		if err != nil || len(rows) != 2 || json.Unmarshal(rows[0].Attachments, &views) != nil || len(views) != 2 || views[0].Name != "report.txt" || views[0].FileID != doc || views[1].FileID != image || conv.Title != "文件对话（2 个）" || bytes.Contains(rows[0].Attachments, []byte(marker)) {
			t.Fatal("mixed message order or data", err)
		}
		download := func(token string) *httptest.ResponseRecorder {
			req := httptest.NewRequestWithContext(ctx, "GET", files+"/"+doc+"/content", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			return res
		}
		if res := download(member); res.Code == 200 || strings.Contains(res.Body.String(), marker) {
			t.Fatal("downloaded by another member")
		}
		if res := download(owner); res.Code != 200 || res.Body.String() != marker || !strings.Contains(res.Header().Get("Content-Disposition"), "report.txt") {
			t.Fatal("download failed", res.Code)
		}
	})
}
