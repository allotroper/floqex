package workflow_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/app/models/core_provider"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	"github.com/allotroper/floqex/api/app/models/upload_storage"
	datasetpb "github.com/allotroper/floqex/api/app/rpc/pb/client/dataset"
	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/dataset"
	svc "github.com/allotroper/floqex/api/app/services/workflow"
	wf "github.com/allotroper/floqex/api/app/services/workflowruntime"
	"github.com/allotroper/floqex/api/library/deepcore/extractor"
	providerTypes "github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/knowledge_base"
	"github.com/allotroper/floqex/api/tests/internal/chatimages"
)

func TestWorkflowImageSearch(t *testing.T) {
	t.Setenv("APPENV_DEEPCORE.DISK_DRIVER", "local")
	f := setupSkillWorkflow(t)
	if err := f.db.AutoMigrate(&core_dataset.CoreDataset{}, &core_dataset.DatasetImage{}, &upload_storage.UploadStorage{}); err != nil {
		t.Fatal(err)
	}
	visual := core_provider.CoreProvider{
		WorkspaceId: "42", ProviderName: providerTypes.DASHSCOPE, IsAvailable: true,
		SecretConfigData: map[string]any{"host": "https://vector.invalid", "secret_key": "test-key"},
	}
	if err := f.db.Create(&visual).Error; err != nil {
		t.Fatal(err)
	}
	encoder := core_provider_model.CoreProviderModel{
		ProviderId: visual.ID, ModelType: providerTypes.MultimodalEmbedding, ModelName: "qwen3-vl-embedding",
		IsAvailable: true, ConfigsData: map[string]any{"dimension": 2560},
	}
	if err := f.db.Create(&encoder).Error; err != nil {
		t.Fatal(err)
	}
	lib, err := dataset.CreateImageDataset(f.ctx, "42", "51", "图库", "", visual.ID, encoder.ID)
	if err != nil {
		t.Fatal(err)
	}
	graphic := chatimages.PNG(t, 3)
	path := filepath.Join(t.TempDir(), "library.png")
	if err := os.WriteFile(path, graphic, 0600); err != nil {
		t.Fatal(err)
	}
	original := upload_storage.UploadStorage{
		WorkspaceId: "42", Type: "datasets", UserId: new("51"),
		UploadFile: extractor.UploadFile{Path: path, Name: "library.png", Extension: "png", MimeType: new("image/png"),
			FileSize: int64(len(graphic)), Hash: new("fixture")},
	}
	if err := f.db.Create(&original).Error; err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(graphic)
	hit := core_dataset.DatasetImage{
		BaseModel: models.BaseModel{ID: "80"}, WorkspaceID: "42", DatasetID: lib.ID, UploadID: original.ID,
		Name: "library.png", MIMEType: "image/png", SizeBytes: int64(len(graphic)), Enabled: true,
		Status: dataset.ImageStatusReady, Version: 1, Digest: hex.EncodeToString(digest[:]),
	}
	if err := f.db.Create(&hit).Error; err != nil {
		t.Fatal(err)
	}
	query := chatimages.PNG(t, 2)
	queries := make(chan *datasetpb.SearchImagesRequest, 16)
	wrapWorkflowUnary(t, func(req, resp any) error {
		search, ok := req.(*datasetpb.SearchImagesRequest)
		if !ok {
			return fmt.Errorf("unexpected request %T", req)
		}
		queries <- search
		resp.(*datasetpb.SearchImagesResponse).Hits = []*datasetpb.ImageHit{
			{ImageId: hit.ID, Version: "1", Score: 0.92},
		}
		return nil
	})

	const prompt = `"user_prompt":"Describe {{bbbbbbbb.images}}"`
	const imageMode = `"image_query_mode":"image","image_query_source":{"node_id":"aaaaaaaa","field":"photo"}`
	raw := fmt.Sprintf(`{"nodes":[
		{"slug":"start","id":"aaaaaaaa","stream":true,"inputs":{"data":[{"name":"text","type":"string"},{"name":"photo","type":"file"}]}},
		{"slug":"knowledge_base","id":"bbbbbbbb","database_id":%q,"dataset_type":"image",%s,
		 "inputs":{"data":[{"name":"query","type":"string","value":"{{aaaaaaaa.text}}"}]}},
		{"slug":"llm","id":"cccccccc","provider_config":{"provider_id":"1","model_id":"2"},%s},
		{"slug":"output_message","id":"dddddddd","inputs":{"data":[{"name":"output","value":"{{cccccccc.answer}}"}]},
		 "return_fields":[{"name":"matches","type":"array","source":"node","node_id":"bbbbbbbb","field":"image_results"}]}
	  ], "edges":[{"from_node_id":"aaaaaaaa","to_node_id":"bbbbbbbb"},{"from_node_id":"bbbbbbbb","to_node_id":"cccccccc"},
	  {"from_node_id":"cccccccc","to_node_id":"dddddddd"}]}`, lib.ID, imageMode, prompt)
	if _, err := svc.SaveAppWorkflow(f.app, "51", json.RawMessage(strings.Replace(raw, `"type":"file"`, `"type":"array[file]"`, 1))); err == nil {
		t.Fatal("graph admitted an image source that can carry multiple files")
	}
	foreign := lib
	foreign.ID, foreign.WorkspaceId = "81", "43"
	if err := f.db.Create(&foreign).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveAppWorkflow(f.app, "51", json.RawMessage(strings.Replace(raw, lib.ID, foreign.ID, 1))); err == nil {
		t.Fatal("graph admitted an image dataset from a different workspace")
	}
	if _, err := svc.SaveAppWorkflow(f.app, "51", json.RawMessage(raw)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishAppWorkflow(f.app, "51"); err == nil {
		t.Fatal("published without a model that accepts images")
	}
	if err := f.db.Table("core_provider_models").Where("id = ?", "2").Update("configs", json.RawMessage(`{"supports_vision":true}`)).Error; err != nil {
		t.Fatal(err)
	}
	release, err := svc.PublishAppWorkflow(f.app, "51")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := wf.PublishedStart(*release.OverrideConfigs)
	if err != nil || !spec.AcceptsImages || spec.AcceptsFiles || len(spec.FileFields) != 1 || spec.FileFields[0].Name != "photo" {
		t.Fatalf("image input was not published for the selected field: %+v, %v", spec, err)
	}

	input := wf.Request{WorkspaceID: "42", AppID: "50", UserID: "51", ConversationID: "123", ImageIDs: []string{"90"},
		LoadImages: func(context.Context) ([]*pb.ImageInput, error) {
			return []*pb.ImageInput{{Data: query, MimeType: "image/png", Source: "turn", Ordinal: 1}}, nil
		}}
	published, _, err := wf.Prepare(f.db, release, input)
	if err != nil {
		t.Fatal(err)
	}
	const textQuery = "红色图案"
	textGraph := strings.Replace(raw, imageMode, `"image_query_mode":"text"`, 1)
	if _, err := svc.SaveAppWorkflow(f.app, "51", json.RawMessage(textGraph)); err != nil {
		t.Fatal(err)
	}
	draft, err := svc.GetAppWorkflow(f.app)
	if err != nil {
		t.Fatal(err)
	}
	debugGraph, err := draft.GraphData.Clone()
	if err != nil {
		t.Fatal(err)
	}
	if wf.AcceptsImages(debugGraph) {
		t.Fatal("LLM prompt citing a library result enabled unrelated turn attachments")
	}
	if err := wf.BindImages(f.db, debugGraph, "42", nil); err != nil {
		t.Fatal(err)
	}
	workflow.AssignGraphRunContext(debugGraph, workflow.RunContext{WorkspaceID: "42"})
	workflow.AssignStartNodeInputs(debugGraph, workflow.UpsertInput(nil, "text", textQuery))
	run := func(graph *workflow.Graph, wantQueryImage bool) {
		t.Helper()
		events := make(chan any, 64)
		answer := workflow.RunGraph(f.ctx, *graph, wf.RunOptions("50", "test"), events)
		if answer.Err != nil || len(queries) != 1 || len(f.stub.calls) != 1 {
			t.Fatalf("expected one search and one model call, got %d and %d: %v", len(queries), len(f.stub.calls), answer.Err)
		}
		matches, ok := answer.Fields["matches"].([]any)
		if !ok || len(matches) != 1 {
			t.Fatalf("structured workflow result is missing: %+v", answer.Fields)
		}
		if result, ok := matches[0].(map[string]any); !ok || result["id"] != hit.ID || result["dataset_id"] != lib.ID {
			t.Fatalf("structured result does not identify the selected image: %+v", matches[0])
		}
		req := <-queries
		if req.GetDatasetId() != lib.ID || wantQueryImage && !bytes.Equal(req.GetImage().GetData(), query) ||
			!wantQueryImage && req.GetText() != textQuery {
			t.Fatal("incorrect search target or query modality")
		}
		inference := <-f.stub.calls
		if inference.GetUserPrompt() != "Describe" || len(inference.GetImages()) != 1 ||
			!bytes.Equal(inference.GetImages()[0].GetData(), graphic) {
			t.Fatalf("vision did not receive the selected library image: %q", inference.GetUserPrompt())
		}
		for event := range events {
			data, err := json.Marshal(event)
			if err != nil || strings.Contains(string(data), base64.StdEncoding.EncodeToString(graphic)) ||
				strings.Contains(string(data), base64.StdEncoding.EncodeToString(query)) {
				t.Fatal("image bytes leaked into workflow events")
			}
		}
	}
	run(published, true)
	run(debugGraph, false)

	search := debugGraph.Nodes[1].(*knowledge_base.Node)
	if err := f.db.Model(&hit).Update("version", 2).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := search.SelectedImages(f.ctx); err == nil {
		t.Fatal("loaded bytes after the selected image changed")
	}

	originalPrompt := strings.Replace(textGraph, prompt, `"user_prompt":"Describe {{aaaaaaaa.text}}"`, 1)
	injected := loadGraph(t, originalPrompt, "42")
	if err := wf.BindImages(f.db, injected, "42", nil); err != nil {
		t.Fatal(err)
	}
	workflow.AssignStartNodeInputs(injected, workflow.UpsertInput(nil, "text", "{{bbbbbbbb.images}}"))
	events := make(chan any, 64)
	result := workflow.RunGraph(f.ctx, *injected, wf.RunOptions("50", "injection-check"), events)
	if result.Err != nil || len(f.stub.calls) != 1 {
		t.Fatalf("expected a normal model call for dynamically interpolated text: %v", result.Err)
	}
	if call := <-f.stub.calls; len(call.GetImages()) != 0 || call.GetUserPrompt() != "Describe {{bbbbbbbb.images}}" {
		t.Fatal("interpolated text affected typed image access")
	}
}
