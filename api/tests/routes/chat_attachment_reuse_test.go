package routes_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	model "github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/filepolicy"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/allotroper/floqex/api/tests/internal/chatimages"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func TestChatAttachmentUploadReuse(t *testing.T) {
	previous := logger.Logger
	logger.Logger = zap.NewNop()
	t.Cleanup(func() { logger.Logger = previous })
	testWorkflowDatabases(t, func(t *testing.T, dialect gorm.Dialector) {
		ctx := chatimages.Context(t)
		t.Setenv("APPENV_CHAT_IMAGES_ENABLED", "true")
		t.Setenv("APPENV_CHAT_IMAGES_WORKSPACES", "")
		router, db, owner, member := externalRouterDB(t, dialect)
		stub := mockImageRPC(t, db)
		const app = "1900000000000000030"
		if err := db.Exec("INSERT INTO core_apps(id, workspace_id, name, mode) VALUES(?,?,?,?)", app, apiWorkspace, "附件复用测试", "workflow").Error; err != nil {
			t.Fatal(err)
		}
		_, publish := workflowRelease(t, app)
		publish(strings.Replace(imageRelease, `"slug":"llm"`, `"slug":"llm","receive_documents":true`, 1))

		const apps = "/v1/workspace/" + apiWorkspace + "/apps/"
		const files = apps + app + "/attachments"
		const ask = "/v1/plaza/workspace/" + apiWorkspace + "/apps/" + app + "/run"
		imageBytes := chatimages.PNG(t, 1)
		documentBytes := []byte("Synthetic report for attachment reuse.")
		type lookup struct {
			Origin string `json:"origin"`
			SHA256 string `json:"sha256"`
			Name   string `json:"name"`
			Size   int    `json:"size_bytes"`
			MIME   string `json:"mime_type"`
		}
		image := lookup{"plaza", fmt.Sprintf("%x", sha256.Sum256(imageBytes)), "", len(imageBytes), "image/png"}
		document := lookup{"plaza", fmt.Sprintf("%x", sha256.Sum256(documentBytes)), "renamed.txt", len(documentBytes), "text/plain"}
		request := func(method, path, token string, data any) *http.Request {
			t.Helper()
			body, err := json.Marshal(data)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(body))
			if token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			req.Header.Set("Content-Type", "application/json")
			return req
		}
		probe := func(path, token string, payload lookup, want int) *attachments.View {
			t.Helper()
			res := httptest.NewRecorder()
			router.ServeHTTP(res, request("POST", path+"/check-upload", token, payload))
			if res.Code != want {
				t.Fatalf("lookup returned HTTP %d, want %d: %s", res.Code, want, res.Body.String())
			}
			if res.Code != http.StatusOK {
				return nil
			}
			if !strings.Contains(res.Header().Get("Cache-Control"), "no-store") ||
				strings.Contains(res.Body.String(), payload.SHA256) ||
				strings.Contains(res.Body.String(), "object_key") {
				t.Fatal("lookup did not keep private storage metadata private")
			}
			var reply struct {
				Status int
				Data   struct{ Attachment json.RawMessage }
			}
			if err := json.Unmarshal(res.Body.Bytes(), &reply); err != nil || reply.Status != 0 || len(reply.Data.Attachment) == 0 {
				t.Fatal("invalid lookup envelope", err)
			}
			var result *attachments.View
			if err := json.Unmarshal(reply.Data.Attachment, &result); err != nil {
				t.Fatal(err)
			}
			return result
		}
		wantMiss := func(path, token string, payload lookup) {
			t.Helper()
			if got := probe(path, token, payload, http.StatusOK); got != nil {
				t.Fatalf("unexpected lookup match for %s", path)
			}
		}
		wantMiss(files, owner, image)
		wantMiss(files, owner, document)
		upload := func(name string, data []byte) attachments.View {
			t.Helper()
			res := postChatFile(t, ctx, router, files, owner, "plaza", name, data)
			var envelope struct{ Data attachments.View }
			if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &envelope) != nil || envelope.Data.FileID == "" {
				t.Fatalf("initial multipart upload failed, HTTP %d: %s", res.Code, res.Body.String())
			}
			return envelope.Data
		}
		run := func(img, doc attachments.View) {
			t.Helper()
			res := httptest.NewRecorder()
			body := gin.H{"attachments": attachments.Inputs{{Type: "image", FileID: img.FileID}, {Type: "file", FileID: doc.FileID}}}
			router.ServeHTTP(&imageStreamRecorder{res}, request("POST", ask, owner, body))
			if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "compared") {
				t.Fatalf("workflow did not complete, HTTP %d: %s", res.Code, res.Body.String())
			}
			for i := 0; i < 3; i++ {
				select {
				case call := <-stub.rounds:
					if len(call.Model.Images) != 1 || !bytes.Equal(call.Model.Images[0].Data, imageBytes) || strings.Contains(call.Model.UserPrompt, string(documentBytes)) || !strings.Contains(call.Model.UserPrompt, doc.Name) || len(call.History) != i {
						t.Fatal("file contents present before tool call or missing references")
					}
					if i == 2 && !strings.Contains(call.History[1].Results[0], string(documentBytes)) {
						t.Fatal("missing read_file result")
					}
				default:
					t.Fatal("missing tool round")
				}
			}
		}
		originalImage, originalDocument := upload("original.png", imageBytes), upload("report.txt", documentBytes)
		run(originalImage, originalDocument)

		// Same app and workspace membership are insufficient to reuse another member's files.
		wantMiss(files, member, image)
		wantMiss(files, member, document)
		wantMiss(apps+"31/attachments", owner, image)
		debug := image
		debug.Origin = "debug"
		wantMiss(files, owner, debug)
		wrongSize := image
		wrongSize.Size++
		wantMiss(files, owner, wrongSize)
		invalidHash := image
		invalidHash.SHA256 = "invalid"
		probe(files, owner, invalidHash, http.StatusUnprocessableEntity)
		invalidOrigin := image
		invalidOrigin.Origin = "api"
		probe(files, owner, invalidOrigin, http.StatusUnprocessableEntity)
		probe(apps+"32/attachments", owner, image, http.StatusNotFound)
		probe("/v1/workspace/1900000000000000002/apps/"+app+"/attachments", owner, image, http.StatusForbidden)
		probe(files, "", image, http.StatusUnauthorized)

		reusedImage, reusedDocument := probe(files, owner, image, http.StatusOK), probe(files, owner, document, http.StatusOK)
		if reusedImage == nil || reusedDocument == nil ||
			reusedImage.FileID == "" || reusedImage.FileID == originalImage.FileID || reusedImage.Type != "image" || reusedImage.Expired ||
			reusedDocument.FileID == "" || reusedDocument.FileID == originalDocument.FileID ||
			reusedDocument.Type != "file" || reusedDocument.Expired || reusedDocument.Name != document.Name {
			t.Fatal("lookup did not issue fresh attachment references with reusable metadata")
		}
		run(*reusedImage, *reusedDocument)

		var rows []model.File
		ids := []string{originalImage.FileID, originalDocument.FileID, reusedImage.FileID, reusedDocument.FileID}
		if err := db.Where("file_id IN ?", ids).Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		byID := make(map[string]model.File, len(rows))
		for _, row := range rows {
			byID[row.FileID] = row
		}
		for _, pair := range [][2]string{{originalImage.FileID, reusedImage.FileID}, {originalDocument.FileID, reusedDocument.FileID}} {
			first, second := byID[pair[0]], byID[pair[1]]
			if first.Status != model.Bound || second.Status != model.Bound ||
				first.ConversationID == nil || second.ConversationID == nil || *first.ConversationID == *second.ConversationID {
				t.Fatal("attachment references did not bind independently to their conversations")
			}
			if first.ObjectKey == "" || first.ObjectKey != second.ObjectKey {
				t.Fatal("reused attachment did not share the original storage object")
			}
		}
		if byID[originalDocument.FileID].Name != originalDocument.Name {
			t.Fatal("reused document renamed prior message")
		}

		get := func(token string) *httptest.ResponseRecorder {
			res := httptest.NewRecorder()
			router.ServeHTTP(res, request("GET", files+"/"+reusedDocument.FileID+"/content", token, nil))
			return res
		}
		if res := get(owner); res.Code != http.StatusOK || !bytes.Equal(res.Body.Bytes(), documentBytes) ||
			!strings.Contains(res.Header().Get("Content-Disposition"), document.Name) {
			t.Fatal("reused document download differs")
		}
		if res := get(member); res.Code != http.StatusNotFound || bytes.Contains(res.Body.Bytes(), documentBytes) {
			t.Fatal("reused document leaked to another member")
		}

		switchUpload := func(enabled bool) {
			t.Helper()
			settings, err := filepolicy.System(db)
			if err != nil {
				t.Fatal(err)
			}
			settings.ChatImagesEnabled = &enabled
			if _, err := filepolicy.SaveSystem(db, settings); err != nil {
				t.Fatal(err)
			}
		}
		switchUpload(false)
		probe(files, owner, image, http.StatusNotFound)
		switchUpload(true)

		if err := db.Model(&model.File{}).Where("file_id IN ?", ids).Update("expires_at", time.Now().UTC().Add(-time.Minute)).Error; err != nil {
			t.Fatal(err)
		}
		wantMiss(files, owner, image)
		wantMiss(files, owner, document)
	})
}
