package routes_test

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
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
	calls              chan *pb.ChatGenerateWorkerRequest
	rounds             chan *pb.HarnessRoundRequest
	answerWithoutTools atomic.Bool
}

func (s *imageRPC) ChatGenerateWorker(_ context.Context, r *pb.ChatGenerateWorkerRequest) (*pb.ChatGenerateWorkerResponse, error) {
	if len(r.Images) != 0 {
		return nil, fmt.Errorf("image reached text-only inference")
	}
	s.calls <- r
	return &pb.ChatGenerateWorkerResponse{Answer: "compared", Done: true}, nil
}

func (s *imageRPC) ChatGenerateStreamWorkerV2(r *pb.ChatGenerateWorkerRequest, stream pb.InferenceService_ChatGenerateStreamWorkerV2Server) error {
	s.calls <- r
	return stream.Send(&pb.ChatGenerateWorkerResponse{Answer: "compared", Done: true})
}

func (s *imageRPC) HarnessRound(_ context.Context, r *pb.HarnessRoundRequest) (*pb.HarnessRoundResponse, error) {
	s.rounds <- r
	if s.answerWithoutTools.Load() {
		return &pb.HarnessRoundResponse{Done: true, Turn: &pb.HarnessTurn{Text: "answered without reading"}}, nil
	}
	switch len(r.History) {
	case 0:
		if !slices.ContainsFunc(r.Tools, func(tool *pb.HarnessTool) bool { return tool.Name == "list_files" }) {
			return nil, fmt.Errorf("file tools missing")
		}
		return &pb.HarnessRoundResponse{Done: true, Turn: &pb.HarnessTurn{Calls: []*pb.HarnessCall{{Id: "list-files", Name: "list_files", Arguments: []byte(`{}`)}}}}, nil
	case 1:
		var files []attachments.FileInfo
		if len(r.History[0].Results) != 1 || json.Unmarshal([]byte(r.History[0].Results[0]), &files) != nil || len(files) != 1 || files[0].ID == "" {
			return nil, fmt.Errorf("file list invalid")
		}
		arg, _ := json.Marshal(map[string]string{"file_id": files[0].ID})
		return &pb.HarnessRoundResponse{Done: true, Turn: &pb.HarnessTurn{Calls: []*pb.HarnessCall{{Id: "read-file", Name: "read_file", Arguments: arg}}}}, nil
	default:
		return &pb.HarnessRoundResponse{Done: true, Turn: &pb.HarnessTurn{Text: "compared"}}, nil
	}
}

func (s *imageRPC) HarnessRoundV2(ctx context.Context, r *pb.HarnessRoundRequest) (*pb.HarnessRoundResponse, error) {
	return s.HarnessRound(ctx, r)
}

type unreadPDFStore struct {
	expected []byte
	writes   atomic.Int32
	reads    atomic.Int32
}

func (s *unreadPDFStore) Put(_ context.Context, _ string, body []byte) error {
	s.writes.Add(1)
	if !bytes.Equal(body, s.expected) {
		return fmt.Errorf("stored PDF differs from upload")
	}
	return nil
}

func (s *unreadPDFStore) Open(context.Context, string) (io.ReadCloser, error) {
	s.reads.Add(1)
	return nil, fmt.Errorf("unexpected PDF read")
}

func (*unreadPDFStore) Delete(context.Context, string) error { return nil }

func routePDF(text string) []byte {
	stream := "BT /F1 12 Tf 20 20 Td (" + text + ") Tj ET\n"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Count 1 /Kids [3 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream), stream),
	}
	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.7\n")
	offsets := make([]int, len(objects))
	for i, object := range objects {
		offsets[i] = pdf.Len()
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&pdf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return pdf.Bytes()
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
	stub := &imageRPC{calls: make(chan *pb.ChatGenerateWorkerRequest, 16), rounds: make(chan *pb.HarnessRoundRequest, 16)}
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
			if agent["accepts_documents"] != nil || (agent["accepts_images"] == true) != want || (agent["image_limits"] != nil) != want || (agent["accepts_files"] == true) != want || (agent["file_limits"] != nil) != want {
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
			if i < 0 || apps[i].ChatImagesEnabled != want || apps[i].AcceptsDocuments != want || apps[i].AcceptsFiles != want || (apps[i].FileLimits != nil) != want || apps[i].AcceptsImages != want || (apps[i].ImageLimits != nil) != want {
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
		if upload.Code != 200 || json.Unmarshal(upload.Body.Bytes(), &result) != nil || result.Data.Type != "file" || result.Data.TextBytes != 0 || strings.Contains(upload.Body.String(), marker) {
			t.Fatal("upload", upload.Code)
		}
		doc := result.Data.FileID
		image := uploadChatImage(t, ctx, router, files, owner, "plaza")
		mixed := fmt.Sprintf(`{"attachments":[{"type":"file","file_id":%q},{"type":"image","file_id":%q}]}`, doc, image)
		run := func(ctx context.Context, path, data string) *httptest.ResponseRecorder {
			req := httptest.NewRequestWithContext(ctx, "POST", path, strings.NewReader(data))
			req.Header.Set("Authorization", "Bearer "+owner)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(&imageStreamRecorder{rec}, req)
			return rec
		}
		for _, path := range []string{ask, "/v1" + base + "/workflows/draws/run"} {
			if rec := run(ctx, path, mixed); rec.Code != 422 || !strings.Contains(rec.Body.String(), "文件") {
				t.Fatalf("unconfigured or debug accepted: %s %d", path, rec.Code)
			}
		}
		if len(stub.calls) > 0 {
			t.Fatal("invalid attachment reached inference")
		}
		publish(strings.Replace(imageRelease, `"slug":"llm"`, `"slug":"llm","receive_documents":true`, 1))
		list, err := plaza.ListReleasedApps(apiWorkspace)
		if err != nil || !slices.ContainsFunc(list, func(row plaza.ReleasedAppRow) bool {
			return row.AppId == app && row.AcceptsImages && row.AcceptsFiles && row.AcceptsDocuments && row.ChatImagesEnabled
		}) {
			t.Fatal("missing publication capability", err)
		}
		rec := run(ctx, ask, mixed)
		if body := rec.Body.String(); rec.Code != 200 || !strings.Contains(body, "compared") || strings.Contains(body, marker) || strings.Contains(body, doc) {
			t.Fatalf("unexpected stream, HTTP %d", rec.Code)
		}
		if len(stub.calls) != 0 || len(stub.rounds) != 3 {
			t.Fatalf("expected three file tool rounds, got %d", len(stub.rounds))
		}
		first, second, third := <-stub.rounds, <-stub.rounds, <-stub.rounds
		if images := first.Model.GetImages(); len(images) != 1 || images[0].Ordinal != 2 || !bytes.Equal(images[0].Data, chatimages.PNG(t, 1)) {
			t.Fatal("wrong image or mixed-attachment order")
		}
		if len(first.History) != 0 || strings.Contains(first.Model.UserPrompt, marker) || strings.Contains(first.Model.SystemPrompt, marker) ||
			strings.Contains(first.Model.UserPrompt, doc) || strings.Contains(second.History[0].Results[0], marker) ||
			!strings.Contains(strings.Join(third.History[1].Results, ""), marker) {
			t.Fatal("file contents should only be available after an explicit read")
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
		const throughReaders = `{"workflow":{"graph":{"nodes":[
			{"id":"aabbccdd","slug":"start","attachment_input":true},
			{"id":"11112222","slug":"llm","image_source":{"node_id":"cccccccc","field":"images"},"file_source":{"node_id":"dddddddd","field":"files"},
			 "user_prompt":"{{aabbccdd.text}}","provider_config":{"provider_id":"40","model_id":"41"}},
			{"id":"cccccccc","slug":"file_read","attachment_source":{"node_id":"aabbccdd","field":"attachments"},
			 "operation":"images","inputs":{"data":[{"name":"ordinal","value":3}]}},
			{"id":"dddddddd","slug":"file_read","attachment_source":{"node_id":"aabbccdd","field":"attachments"},"operation":"list"},
			{"id":"bbbbbbbb","slug":"output_message","inputs":{"data":[{"name":"output","value":"{{11112222.answer}}"}]}}
		],"edges":[{"from_node_id":"aabbccdd","to_node_id":"cccccccc"},{"from_node_id":"aabbccdd","to_node_id":"dddddddd"}]}}}`
		t.Run("typed attachment sources", func(t *testing.T) {
			publish(strings.Replace(throughReaders, `"operation":"list"`, `"operation":"read","inputs":{"data":[{"name":"ordinal","value":2}]}`, 1))
			list, err := plaza.ListReleasedApps(apiWorkspace)
			if err != nil || !slices.ContainsFunc(list, func(item plaza.ReleasedAppRow) bool {
				return item.AppId == app && item.AcceptsFiles && item.AcceptsImages
			}) {
				t.Fatal("published reader capabilities missing", err)
			}
			file := func(name string, data []byte) string {
				t.Helper()
				rec := postChatFile(t, ctx, router, files, owner, "plaza", name, data)
				var v struct{ Data attachments.View }
				if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil || v.Data.FileID == "" {
					t.Fatalf("upload failed: %d", rec.Code)
				}
				return v.Data.FileID
			}
			const selected = "selected-file-marker"
			const omitted = "omitted-file-marker"
			request := fmt.Sprintf(`{"query":"review","attachments":[{"type":"image","file_id":%q},{"type":"file","file_id":%q},{"type":"image","file_id":%q},{"type":"file","file_id":%q}]}`,
				file("first.png", chatimages.PNG(t, 1)), file("selected.txt", []byte(selected)),
				file("second.png", chatimages.PNG(t, 2)), file("omitted.txt", []byte(omitted)))
			response := run(ctx, ask, request)
			if response.Code != 200 || !strings.Contains(response.Body.String(), "compared") || len(stub.rounds) != 3 || len(stub.calls) != 0 {
				t.Fatalf("source-bound workflow did not complete, HTTP %d, rounds %d", response.Code, len(stub.rounds))
			}
			for step := 0; step < 3; step++ {
				round := <-stub.rounds
				pics := round.Model.GetImages()
				if len(pics) != 1 || pics[0].Ordinal != 3 || !bytes.Equal(pics[0].Data, chatimages.PNG(t, 2)) {
					t.Fatal("LLM received images outside the selection")
				}
				raw, _ := json.Marshal(round)
				if !strings.Contains(round.Model.UserPrompt, "selected.txt") || bytes.Contains(raw, []byte("omitted.txt")) ||
					bytes.Contains(raw, []byte(omitted)) || bytes.Contains(raw, []byte(selected)) != (step == 2) {
					t.Fatal("file selection or tool visibility mismatch")
				}
			}
		})
		const oneReader = `{"workflow":{"graph":{"nodes":[
			{"id":"aabbccdd","slug":"start","attachment_input":true},
			{"id":"cccccccc","slug":"file_read","operation":"attachments","attachment_source":{"node_id":"aabbccdd","field":"attachments"}},
			{"id":"11112222","slug":"llm","image_source":{"node_id":"cccccccc","field":"images"},"file_source":{"node_id":"cccccccc","field":"files"},
			 "user_prompt":"{{aabbccdd.text}}","provider_config":{"provider_id":"40","model_id":"41"}},
			{"id":"bbbbbbbb","slug":"output_message","inputs":{"data":[{"name":"output","value":"{{11112222.answer}}"}]}}
		],"edges":[{"from_node_id":"aabbccdd","to_node_id":"cccccccc"}]}}}`
		t.Run("single reader", func(t *testing.T) {
			const fileSource = `"file_source":{"node_id":"cccccccc","field":"files"},`
			const imageSource = `"image_source":{"node_id":"cccccccc","field":"images"},`
			for _, tc := range []struct {
				name, omit  string
				image, file bool
			}{
				{"mixed", "", true, true},
				{"images only", "", true, false},
				{"text only", "", false, false},
				{"file output unbound", fileSource, true, true},
				{"image output unbound", imageSource, true, true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					publish(strings.Replace(oneReader, tc.omit, "", 1))
					refs := []attachments.Input{}
					if tc.image {
						refs = append(refs, attachments.Input{Type: "image", FileID: uploadChatImage(t, ctx, router, files, owner, "plaza")})
					}
					if tc.file {
						rec := postChatFile(t, ctx, router, files, owner, "plaza", "summary.txt", []byte(marker))
						var v struct{ Data attachments.View }
						if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &v) != nil || v.Data.FileID == "" {
							t.Fatal("upload failed", rec.Code)
						}
						refs = append(refs, attachments.Input{Type: "file", FileID: v.Data.FileID})
					}
					body, _ := json.Marshal(gin.H{"query": "review", "attachments": refs})
					response := run(ctx, ask, string(body))
					if response.Code != 200 || !strings.Contains(response.Body.String(), "compared") {
						t.Fatalf("single reader failed, HTTP %d", response.Code)
					}
					var request *pb.ChatGenerateWorkerRequest
					if tc.file && tc.omit != fileSource {
						if len(stub.rounds) != 3 || len(stub.calls) != 0 {
							t.Fatal("expected one file tool loop")
						}
						initial, listing, read := <-stub.rounds, <-stub.rounds, <-stub.rounds
						request = initial.Model
						if !strings.Contains(request.UserPrompt, "summary.txt") || strings.Contains(request.UserPrompt, marker) ||
							strings.Contains(listing.History[0].Results[0], marker) || !strings.Contains(read.History[1].Results[0], marker) {
							t.Fatal("file body must only appear after the read tool is called")
						}
					} else {
						if len(stub.rounds) != 0 || len(stub.calls) != 1 {
							t.Fatal("empty or unbound file output exposed file tools")
						}
						request = <-stub.calls
						if request.UserPrompt != "review" {
							t.Fatal("empty or unbound file output changed the prompt")
						}
					}
					if tc.image && tc.omit != imageSource {
						if len(request.Images) != 1 || request.Images[0].Ordinal != 1 || !bytes.Equal(request.Images[0].Data, chatimages.PNG(t, 1)) {
							t.Fatal("selected image was missing or changed")
						}
					} else if len(request.Images) != 0 {
						t.Fatal("empty or unbound image output sent images")
					}
				})
			}
		})
		const promptReader = `{"workflow":{"graph":{"nodes":[
			{"id":"aabbccdd","slug":"start","attachment_input":true},
			{"id":"reader","slug":"file_read","operation":"attachments","attachment_source":{"node_id":"aabbccdd","field":"attachments"}},
			{"id":"11112222","slug":"llm","user_prompt":"{{aabbccdd.text}}","provider_config":{"provider_id":"40","model_id":"41"}},
			{"id":"bbbbbbbb","slug":"output_message","inputs":{"data":[{"name":"output","value":"{{11112222.answer}}"}]}}
		],"edges":[{"from_node_id":"aabbccdd","to_node_id":"reader"}]}}}`
		prompt := func(s string) string {
			return strings.Replace(promptReader, "{{aabbccdd.text}}", s, 1)
		}
		t.Run("prompt variables", func(t *testing.T) {
			const literal = "literal {{reader.files}} {{reader.images}} {{aabbccdd.text}}"
			post := func(name, body string) string {
				t.Helper()
				rec := postChatFile(t, ctx, router, files, owner, "plaza", name, []byte(body))
				var v struct{ Data attachments.View }
				if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &v) != nil || v.Data.FileID == "" {
					t.Fatal("upload failed", rec.Code)
				}
				return v.Data.FileID
			}
			publish(prompt("before {{reader.text}} after {{aabbccdd.text}}"))
			body := fmt.Sprintf(`{"query":"{{reader.files}}","attachments":[{"type":"file","file_id":%q},{"type":"file","file_id":%q},{"type":"image","file_id":%q}]}`,
				post("a.txt", literal), post("b.md", "second"), uploadChatImage(t, ctx, router, files, owner, "plaza"))
			response := run(ctx, ask, body)
			if response.Code != 200 || !strings.Contains(response.Body.String(), "compared") ||
				strings.Contains(response.Body.String(), literal) || len(stub.calls) != 1 || len(stub.rounds) != 0 {
				t.Fatalf("expected one plain completion, got HTTP %d, %d calls and %d tool rounds", response.Code, len(stub.calls), len(stub.rounds))
			}
			request := <-stub.calls
			if request.UserPrompt != "before "+literal+"\n\nsecond after {{reader.files}}" || len(request.Images) != 0 ||
				strings.Contains(request.SystemPrompt, literal) {
				t.Fatal("text was missing, re-evaluated as template syntax, or granted attachment access")
			}
			publish(strings.Replace(prompt("review {{reader.text}}"), `"operation":"attachments"`,
				`"operation":"read","inputs":{"data":[{"name":"ordinal","value":2}]}`, 1))
			response = run(ctx, ask, fmt.Sprintf(`{"attachments":[{"type":"file","file_id":%q},{"type":"file","file_id":%q}]}`,
				post("first.txt", "unselected"), post("second.txt", "selected")))
			if response.Code != 200 || len(stub.calls) != 1 || (<-stub.calls).UserPrompt != "review selected" || len(stub.rounds) != 0 {
				t.Fatal("explicit read did not interpolate only the selected text")
			}
			publish(prompt("{{aabbccdd.text}}{{reader.text}}"))
			response = run(ctx, ask, `{"query":"no files"}`)
			if response.Code != 200 || len(stub.calls) != 1 || (<-stub.calls).UserPrompt != "no files" {
				t.Fatal("optional missing attachment should insert an empty string")
			}
			response = run(ctx, ask, fmt.Sprintf(`{"attachments":[{"type":"file","file_id":%q}]}`, post("raw.bin", "private\x00data")))
			if len(stub.calls) != 0 || len(stub.rounds) != 0 || strings.Contains(response.Body.String(), "private") ||
				strings.Contains(response.Body.String(), "compared") || !strings.Contains(response.Body.String(), "failed") {
				t.Fatalf("unsupported file was sent to inference or failed silently, HTTP %d", response.Code)
			}
			publish(prompt("review {{reader.images}}{{reader.files}}{{reader.images}}"))
			body = fmt.Sprintf(`{"attachments":[{"type":"file","file_id":%q},{"type":"image","file_id":%q}]}`,
				post("report.txt", literal), uploadChatImage(t, ctx, router, files, owner, "plaza"))
			response = run(ctx, ask, body)
			if response.Code != 200 || !strings.Contains(response.Body.String(), "compared") ||
				len(stub.calls) != 0 || len(stub.rounds) != 3 {
				t.Fatalf("prompt did not bind tool and vision inputs, HTTP %d", response.Code)
			}
			initial, listing, read := <-stub.rounds, <-stub.rounds, <-stub.rounds
			if len(initial.Model.Images) != 1 || initial.Model.Images[0].Ordinal != 2 ||
				!strings.Contains(initial.Model.UserPrompt, "report.txt") || strings.Contains(initial.Model.UserPrompt, "reader.") ||
				strings.Contains(initial.Model.UserPrompt, "map[") || strings.Contains(initial.Model.UserPrompt, literal) ||
				strings.Contains(listing.History[0].Results[0], literal) || !strings.Contains(read.History[1].Results[0], literal) {
				t.Fatal("wrong prompt or attachments after variable binding")
			}
		})
		t.Run("extract attachment text", func(t *testing.T) {
			graph := strings.Replace(prompt("review {{reader.text}}{{reader.images}}"), `"operation":"attachments"`, `"operation":"extract","include_files":true,"include_images":true,"required":true`, 1)
			graph = strings.Replace(graph, `"slug":"output_message"`, `"slug":"output_message","return_fields":[{"name":"documents","type":"array","source":"node","node_id":"reader","field":"text"}]`, 1)
			publish(graph)
			upload := func(origin, name string, body []byte) string {
				t.Helper()
				rec := postChatFile(t, ctx, router, files, owner, origin, name, body)
				var v struct{ Data attachments.View }
				if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil || v.Data.FileID == "" {
					t.Fatalf("upload failed: HTTP %d", rec.Code)
				}
				return v.Data.FileID
			}
			const first, second = "first parsed document", "second parsed document"
			pdf := routePDF("synthetic PDF source text")
			var conversions atomic.Int32
			converter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/v1/convert/file" {
					http.Error(w, "unexpected conversion endpoint", http.StatusNotFound)
					return
				}
				original, _, err := r.FormFile("files")
				if err != nil {
					http.Error(w, "missing PDF part", http.StatusBadRequest)
					return
				}
				defer original.Close()
				body, err := io.ReadAll(original)
				if err != nil || !bytes.Equal(body, pdf) || r.FormValue("from_formats") != "pdf" {
					http.Error(w, "unexpected PDF data or metadata", http.StatusBadRequest)
					return
				}
				conversions.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(gin.H{"status": "success", "document": gin.H{"md_content": second}})
			}))
			t.Cleanup(converter.Close)
			t.Setenv("APPENV_DEEPCORE.DOCLING_URL", converter.URL)
			imageID := uploadChatImage(t, ctx, router, files, owner, "plaza")
			request := fmt.Sprintf(`{"attachments":[{"type":"file","file_id":%q},{"type":"image","file_id":%q},{"type":"file","file_id":%q}]}`,
				upload("plaza", "first.txt", []byte(first)), imageID, upload("plaza", "second.pdf", pdf))
			if conversions.Load() != 0 {
				t.Fatal("PDF upload converted before workflow execution")
			}
			response := run(ctx, ask, request)
			if response.Code != 200 || !strings.Contains(response.Body.String(), "compared") || len(stub.calls) != 1 || len(stub.rounds) != 0 {
				t.Fatalf("expected one completion without file tools, HTTP %d: %s", response.Code, response.Body.String())
			}
			if conversions.Load() != 1 {
				t.Fatalf("expected one automatic PDF conversion, got %d", conversions.Load())
			}
			call := <-stub.calls
			if call.UserPrompt != "review "+first+"\n\n"+second || len(call.Images) != 1 || call.Images[0].Ordinal != 2 ||
				!bytes.Equal(call.Images[0].Data, chatimages.PNG(t, 1)) {
				t.Fatalf("expected ordered text and separate vision input, prompt=%q", call.UserPrompt)
			}
			// The Plaza stream only projects the assistant reply. Debugging
			// also exposes typed return fields from the same graph.
			debug := fmt.Sprintf(`{"attachments":[{"type":"file","file_id":%q},{"type":"file","file_id":%q}]}`,
				upload("debug", "first.txt", []byte(first)), upload("debug", "second.pdf", pdf))
			response = run(ctx, "/v1"+base+"/workflows/draws/run", debug)
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"documents":["first parsed document","second parsed document"]`) {
				t.Fatal("workflow did not return extracted texts as an array")
			}
			if len(stub.calls) != 1 || len(stub.rounds) != 0 {
				t.Fatal("debug extract enabled file tools")
			}
			<-stub.calls
			response = run(ctx, "/v1"+base+"/workflows/draws/run", `{"inputs":{"text":"no attachments"}}`)
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"documents":[]`) ||
				len(stub.calls) != 1 || len(stub.rounds) != 0 {
				t.Fatal("a saved required flag prevented running without attachments or changed the text array type")
			}
			empty := <-stub.calls
			if empty.UserPrompt != "review" || len(empty.Images) != 0 {
				t.Fatal("missing attachments must expand to an empty string and supply no images")
			}
			bad := fmt.Sprintf(`{"attachments":[{"type":"file","file_id":%q}]}`, upload("plaza", "invalid.bin", []byte("private\x00payload")))
			response = run(ctx, ask, bad)
			if len(stub.calls) != 0 || len(stub.rounds) != 0 || !strings.Contains(response.Body.String(), "failed") ||
				strings.Contains(response.Body.String(), "private") {
				t.Fatal("extraction failure reached inference, leaked content or failed silently")
			}
		})
		t.Run("PDF without tool calls", func(t *testing.T) {
			publish(prompt("{{aabbccdd.text}} {{reader.files}}"))
			const filename = "unread.pdf"
			const pdfText = "synthetic private PDF text"
			pdf := routePDF(pdfText)
			store := &unreadPDFStore{expected: pdf}
			pdfContext := attachments.WithResources(ctx, attachments.Resources{Objects: store})

			var parses atomic.Int32
			converter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				parses.Add(1)
				http.Error(w, "unexpected PDF conversion", http.StatusInternalServerError)
			}))
			defer converter.Close()
			t.Setenv("APPENV_DEEPCORE.DOCLING_URL", converter.URL)

			stub.answerWithoutTools.Store(true)
			t.Cleanup(func() { stub.answerWithoutTools.Store(false) })
			uploaded := postChatFile(t, pdfContext, router, files, owner, "plaza", filename, pdf)
			var result struct{ Data attachments.View }
			if uploaded.Code != 200 || json.Unmarshal(uploaded.Body.Bytes(), &result) != nil ||
				result.Data.FileID == "" || result.Data.Type != "file" || result.Data.Name != filename ||
				result.Data.SizeBytes != int64(len(pdf)) || result.Data.TextBytes != 0 {
				t.Fatalf("PDF upload failed or included parsed metadata, HTTP %d", uploaded.Code)
			}
			const question = "Please acknowledge the PDF."
			body := fmt.Sprintf(`{"query":%q,"attachments":[{"type":"file","file_id":%q}]}`, question, result.Data.FileID)
			response := run(pdfContext, ask, body)
			reply := response.Body.String()
			if response.Code != 200 || !strings.Contains(reply, "answered without reading") ||
				strings.Contains(reply, pdfText) || strings.Contains(reply, result.Data.FileID) {
				t.Fatalf("workflow did not answer directly without exposing file data, HTTP %d", response.Code)
			}
			if len(stub.calls) != 0 || len(stub.rounds) != 1 {
				t.Fatalf("expected one model round with no file calls, got %d rounds", len(stub.rounds))
			}
			first := <-stub.rounds
			prompt := first.GetModel().GetUserPrompt()
			var manifest []attachments.FileInfo
			line := prompt[strings.LastIndex(prompt, "\n")+1:]
			if len(first.History) != 0 || !strings.Contains(prompt, question) ||
				!slices.ContainsFunc(first.Tools, func(tool *pb.HarnessTool) bool { return tool.Name == "parse_document" }) ||
				json.Unmarshal([]byte(line), &manifest) != nil || len(manifest) != 1 ||
				manifest[0].Name != filename || manifest[0].SizeBytes != int64(len(pdf)) || !strings.HasPrefix(manifest[0].ID, "f_") ||
				strings.Contains(prompt, pdfText) || strings.Contains(prompt, result.Data.FileID) ||
				strings.Contains(first.GetModel().GetSystemPrompt(), pdfText) {
				t.Fatal("initial model request should contain PDF metadata and an opaque reference only")
			}
			if store.writes.Load() != 1 || store.reads.Load() != 0 || parses.Load() != 0 {
				t.Fatalf("unexpected PDF I/O, writes=%d reads=%d parses=%d", store.writes.Load(), store.reads.Load(), parses.Load())
			}
		})
	})
}

func TestWorkflowFileReadRuns(t *testing.T) {
	previous := logger.Logger
	logger.Logger = zap.NewNop()
	t.Cleanup(func() { logger.Logger = previous })
	testWorkflowDatabases(t, func(t *testing.T, dialect gorm.Dialector) {
		t.Setenv("APPENV_CHAT_IMAGES_ENABLED", "true")
		t.Setenv("APPENV_CHAT_IMAGES_WORKSPACES", "")
		ctx := chatimages.Context(t)
		router, db, owner, _ := externalRouterDB(t, dialect)
		const app = "1900000000000000030"
		const base = "/v1/workspace/" + apiWorkspace + "/apps/" + app
		if err := db.Exec("INSERT INTO core_apps(id, workspace_id, name, mode) VALUES(?,?,?,?)", app, apiWorkspace, "文件阅读", "workflow").Error; err != nil {
			t.Fatal(err)
		}
		_, publish := workflowRelease(t, app)
		const reader = `{"workflow":{"graph":{"nodes":[
			{"id":"aabbccdd","slug":"start","attachment_input":true},
			{"id":"11112222","slug":"file_read","attachment_source":{"node_id":"aabbccdd","field":"attachments"},"operation":"search","inputs":{"data":[{"name":"ordinal","value":1},{"name":"query","value":"marker"}]}},
			{"id":"bbbbbbbb","slug":"output_message","inputs":{"data":[{"name":"output","value":"{{11112222.text}}"}]}}
			],"edges":[{"from_node_id":"aabbccdd","to_node_id":"11112222"},{"from_node_id":"11112222","to_node_id":"bbbbbbbb"}]}}}`
		publish(reader)
		const marker = "synthetic marker from the explicit search"
		upload := func(path, actor, origin, name, contents string) string {
			t.Helper()
			rec := postChatFile(t, ctx, router, path, actor, origin, name, []byte(contents))
			var response struct{ Data attachments.View }
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &response) != nil || response.Data.Type != "file" || response.Data.FileID == "" || strings.Contains(rec.Body.String(), contents) {
				t.Fatalf("file upload failed, HTTP %d", rec.Code)
			}
			return response.Data.FileID
		}
		input := func(ids ...string) string {
			refs := make([]attachments.Input, 0, len(ids))
			for _, id := range ids {
				refs = append(refs, attachments.Input{Type: "file", FileID: id})
			}
			data, _ := json.Marshal(map[string]any{"attachments": refs})
			return string(data)
		}
		debug := func(ids ...string) *httptest.ResponseRecorder {
			req := httptest.NewRequestWithContext(ctx, "POST", base+"/workflows/draws/run", strings.NewReader(input(ids...)))
			req.Header.Set("Authorization", "Bearer "+owner)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(&imageStreamRecorder{rec}, req)
			return rec
		}
		const secondMarker = "second marker in the same turn"
		for _, tt := range []struct {
			selector string
			second   bool
		}{
			{`{"name":"ordinal","value":1}`, false},
			{`{"name":"filename","value":"other.log"}`, true},
			{`{"name":"all","value":true}`, true},
		} {
			publish(strings.Replace(reader, `{"name":"ordinal","value":1}`, tt.selector, 1))
			first := upload(base+"/attachments", owner, "debug", "arbitrary.log", marker)
			second := upload(base+"/attachments", owner, "debug", "other.log", secondMarker)
			rec := debug(first, second)
			body := rec.Body.String()
			wantFirst := !strings.Contains(tt.selector, "filename")
			if rec.Code != 200 || strings.Contains(body, marker) != wantFirst || strings.Contains(body, secondMarker) != tt.second {
				t.Fatalf("file_read did not return the selected text windows, HTTP %d", rec.Code)
			}
			var redacted bool
			for _, line := range strings.Split(rec.Body.String(), "\n") {
				if strings.Contains(line, `"node_type":"file_read"`) && strings.Contains(line, `"event":"node_finished"`) {
					redacted = strings.Contains(line, `"outputs_redacted":true`) && !strings.Contains(line, marker) && !strings.Contains(line, secondMarker)
				}
			}
			if !redacted {
				t.Fatal("file reader debugging event was not redacted")
			}
		}
		publish(strings.Replace(reader, `"slug":"start"`, `"slug":"start","async":true`, 1))
		call := externalCalls(t, router)
		issue := func(name string) string {
			return call("POST", keyPath, owner, gin.H{"name": name, "scopes": []string{"agents:read", "agents:run", "runs:read"}, "app_ids": []string{app}}, 201)["secret"].(string)
		}
		key, other := issue("file reader"), issue("unauthorized for file")
		catalog := call("GET", agentsPath, key, nil, 200)["agents"].([]any)
		if len(catalog) != 1 || catalog[0].(map[string]any)["accepts_files"] != true || catalog[0].(map[string]any)["file_limits"] == nil {
			t.Fatal("published file_read capability missing")
		}
		endpoint := agentsPath + "/" + app
		id := upload(endpoint+"/files", key, "", "arbitrary.log", marker)
		submit := func(actor string) *httptest.ResponseRecorder {
			req := httptest.NewRequestWithContext(ctx, "POST", endpoint+"/runs", strings.NewReader(input(id)))
			req.Header.Set("Authorization", "Bearer "+actor)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			return rec
		}
		if rec := submit(other); rec.Code != 404 {
			t.Fatalf("cross-key file accepted, HTTP %d", rec.Code)
		}
		queued := workflowResponse(t, submit(key), 202)
		var payload string
		if err := db.Table("api_workflow_runs").Where("id=?", queued["run_id"]).Select("payload").Take(&payload).Error; err != nil ||
			!strings.Contains(payload, "file_request_v2") || strings.Contains(payload, marker) {
			t.Fatal("invalid queued file projection", err)
		}
		publish(echoRelease)
		if ok, err := external.ProcessWorkflow(ctx, db); !ok || err != nil {
			t.Fatal("file workflow did not execute", err)
		}
		out := call("GET", endpoint+"/runs/"+queued["run_id"].(string), key, nil, 200)
		if out["status"] != "succeeded" || out["answer"] != marker {
			t.Fatal("worker did not read from pinned workflow version")
		}
	})
}
