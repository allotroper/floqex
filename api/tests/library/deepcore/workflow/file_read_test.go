package workflow_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"strings"
	"sync/atomic"
	"testing"

	model "github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/app/models/file_policy"
	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/file_read"
	"github.com/allotroper/floqex/api/tests/internal/chatimages"
	"gorm.io/gorm"
)

type attachmentReadSpy struct {
	objects map[string][]byte
	reads   atomic.Int32
}

func (s *attachmentReadSpy) Put(_ context.Context, key string, body []byte) error {
	s.objects[key] = bytes.Clone(body)
	return nil
}

func (s *attachmentReadSpy) Open(_ context.Context, key string) (io.ReadCloser, error) {
	s.reads.Add(1)
	body, ok := s.objects[key]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(body)), nil
}

func (s *attachmentReadSpy) Delete(_ context.Context, key string) error {
	delete(s.objects, key)
	return nil
}

func TestFileReadAttachmentReferences(t *testing.T) {
	t.Run("capabilities and legacy default", func(t *testing.T) {
		node := file_read.Create()
		for _, tc := range []struct {
			operation string
			images    bool
			files     bool
			valid     bool
		}{
			{"", false, true, true}, {"list", false, true, true}, {"read", false, true, true},
			{"search", false, true, true}, {"parse", false, true, true}, {"images", true, false, true},
			{"attachments", true, true, true}, {"unsupported", false, false, false},
		} {
			node.Operation = tc.operation
			if node.ReadsImages() != tc.images || node.ReadsFiles() != tc.files || (node.Validate() == nil) != tc.valid {
				t.Errorf("operation %q reports the wrong capabilities", tc.operation)
			}
		}
		for _, tc := range []struct {
			name   string
			op     string
			images *bool
			files  *bool
			wantI  bool
			wantF  bool
		}{
			{"inferred files", "list", nil, nil, false, true},
			{"explicit images only", "list", new(true), new(false), true, false},
			{"explicit files only", "attachments", new(false), new(true), false, true},
			{"mixed read", "read", new(true), new(true), true, true},
			{"legacy images", "images", nil, nil, true, false},
			{"explicit empty denied", "attachments", new(false), new(false), false, false},
			{"invalid operation denied", "broken", new(true), new(true), false, false},
		} {
			node := file_read.Create()
			node.Operation, node.IncludeImages, node.IncludeFiles = tc.op, tc.images, tc.files
			if node.ReadsImages() != tc.wantI || node.ReadsFiles() != tc.wantF ||
				(node.Validate() == nil) != (tc.wantI || tc.wantF) {
				t.Errorf("%s does not honor output overrides", tc.name)
			}
		}
		var graph workflow.Graph
		err := json.Unmarshal([]byte(`{"nodes":[{"id":"reader","slug":"file_read"}],"edges":[]}`), &graph)
		if err != nil {
			t.Fatal(err)
		}
		if reader := graph.Nodes[0].(*file_read.Node); reader.ReadsImages() || !reader.ReadsFiles() {
			t.Fatal("old graph without an operation gained image permission")
		}
	})

	t.Run("empty and errors", func(t *testing.T) {
		node := file_read.Create()
		if err := json.Unmarshal([]byte(`{"operation":"attachments","required":true}`), node); err != nil {
			t.Fatal(err)
		}
		result := node.Run(t.Context()).Final()
		raw := referenceOutputs(t, result)
		if result.Status != base.RunStatusSuccess || string(raw) != `{"files":[],"images":[],"text":[]}` || node.SelectedFiles() != nil {
			t.Fatalf("optional empty attachment outputs differ: %s %s", result.Status, raw)
		}
		if images, err := node.SelectedImages(t.Context()); err != nil || images != nil {
			t.Fatal("empty operation gained image access")
		}
		node.LoadImages = func(context.Context) ([]*pb.ImageInput, error) {
			t.Error("combined metadata operation called a raw image loader")
			return nil, nil
		}
		if result := node.Run(t.Context()).Final(); result.Status != base.RunStatusFailed || !strings.Contains(result.Error, "元数据") {
			t.Fatal("raw-only image loader must report a configuration problem")
		}
	})

	t.Run("metadata and deferred access", func(t *testing.T) {
		fixture := setupSkillWorkflow(t)
		store := &attachmentReadSpy{objects: make(map[string][]byte)}
		ctx := attachments.WithResources(chatimages.Context(t), attachments.Resources{Objects: store})
		t.Setenv("APPENV_CHAT_IMAGES_ENABLED", "true")
		t.Setenv("APPENV_CHAT_IMAGES_WORKSPACES", "")
		db := fixture.db.WithContext(ctx)
		if err := db.AutoMigrate(&model.File{}, &model.Ref{}, &file_policy.Policy{}); err != nil {
			t.Fatal(err)
		}
		policy := file_policy.Default()
		if err := db.Create(&policy).Error; err != nil {
			t.Fatal(err)
		}
		scope := attachments.Scope{WorkspaceID: "42", AppID: "50", ActorID: "51", Origin: "debug"}
		original := chatimages.PNG(t, 2)
		image, err := attachments.UploadNamed(ctx, db, scope, "reference.png", original, "image/png")
		if err != nil {
			t.Fatal(err)
		}
		const privateText = "file content should stay unopened"
		file, err := attachments.UploadNamed(ctx, db, scope, "note.txt", []byte(privateText), "text/plain")
		if err != nil {
			t.Fatal(err)
		}
		run := attachments.Run{Scope: scope, Kind: "workflow", ID: "read-attachment-refs"}
		if err := db.Transaction(func(tx *gorm.DB) error {
			return attachments.Bind(tx, run, attachments.Inputs{{Type: file.Type, FileID: file.FileID}, {Type: image.Type, FileID: image.FileID}})
		}); err != nil {
			t.Fatal(err)
		}
		files := &attachments.FileAccess{DB: db, Run: run, Current: true}
		images := attachments.NewImageAccess(db, run, "")
		node := file_read.Create()
		node.Operation = "attachments"
		for _, tc := range []struct {
			name   string
			files  *attachments.FileAccess
			images *attachments.ImageAccess
		}{{"both", files, images}, {"file only", files, nil}, {"image only", nil, images}} {
			node.Files, node.Images = tc.files, tc.images
			res := node.Run(ctx).Final()
			var list struct {
				Files  []attachments.FileInfo
				Images []attachments.ImageInfo
			}
			raw := referenceOutputs(t, res)
			if res.Status != base.RunStatusSuccess || json.Unmarshal(raw, &list) != nil ||
				bytes.Contains(raw, []byte(privateText)) || bytes.Contains(raw, []byte(image.FileID)) ||
				bytes.Contains(raw, []byte(file.FileID)) || store.reads.Load() != 0 {
				t.Fatalf("%s did not produce reference-only outputs: %s %q", tc.name, res.Status, res.Error)
			}
			if len(list.Files) > 0 != (tc.files != nil) || len(list.Images) > 0 != (tc.images != nil) {
				t.Fatalf("%s has incorrect references: %s", tc.name, raw)
			}
			if tc.files != nil {
				if node.SelectedFiles() == nil || len(list.Files) != 1 || list.Files[0].Ordinal != 1 || list.Files[0].Name != "note.txt" {
					t.Fatal("file permission or original ordinal was lost")
				}
			} else if node.SelectedFiles() != nil {
				t.Fatal("previous run's file permission was retained")
			}
			if tc.images != nil && (len(list.Images) != 1 || list.Images[0].Ordinal != 2 || list.Images[0].MimeType != "image/png") {
				t.Fatal("image metadata lost original ordinal or media type")
			}
		}
		loaded, err := node.SelectedImages(ctx)
		if err != nil || len(loaded) != 1 || !bytes.Equal(loaded[0].Data, original) || store.reads.Load() != 1 {
			t.Fatal("downstream image read did not load the selected original", err)
		}
		node.Files, node.Images = files, nil
		if res := node.Run(ctx).Final(); res.Status != base.RunStatusSuccess || store.reads.Load() != 1 {
			t.Fatal("reference selection read the original")
		}
		for range 2 {
			text, err := node.SelectedText(ctx)
			if err != nil || len(text) != 1 || text[0] != privateText || store.reads.Load() != 2 {
				t.Fatalf("text reference failed or reopened file: %v", err)
			}
			text[0] = "changed"
		}
		node.Operation = "list"
		node.IncludeImages, node.IncludeFiles = new(true), new(true)
		node.Files, node.Images = files, images
		node.Inputs = nil
		combined := node.Run(ctx).Final()
		if combined.Status != base.RunStatusSuccess || store.reads.Load() != 2 {
			t.Fatal("list with both capabilities opened an original before a prompt")
		}
		var both map[string]any
		if err := json.Unmarshal(referenceOutputs(t, combined), &both); err != nil || len(both["images"].([]any)) != 1 || len(both["files"].([]any)) != 1 {
			t.Fatalf("list overrides did not output both references: %v", err)
		}
		text, err := node.SelectedText(ctx)
		if err != nil || len(text) != 1 || text[0] != privateText || store.reads.Load() != 3 {
			t.Fatal("list text was not lazily read for a prompt", err)
		}

		node.Operation, node.IncludeImages, node.IncludeFiles = "attachments", new(false), new(true)
		filesOnly := node.Run(ctx).Final()
		var fileOutput map[string]any
		if filesOnly.Status != base.RunStatusSuccess || json.Unmarshal(referenceOutputs(t, filesOnly), &fileOutput) != nil ||
			fileOutput["images"] != nil || len(fileOutput["files"].([]any)) != 1 || store.reads.Load() != 3 {
			t.Fatal("files-only override read or output disabled images")
		}
		text, err = node.SelectedText(ctx)
		if err != nil || len(text) != 1 || text[0] != privateText || store.reads.Load() != 4 {
			t.Fatal("files-only attachments did not lazily expose selected text", err)
		}

		node.Operation, node.IncludeImages, node.IncludeFiles = "read", new(true), new(true)
		node.Inputs = &base.Inputs{Data: []base.Input{{Name: "all", Type: constant.ParameterTypeBool, Value: true}}}
		mixedRead := node.Run(ctx).Final()
		var mixed map[string]any
		if mixedRead.Status != base.RunStatusSuccess || json.Unmarshal(referenceOutputs(t, mixedRead), &mixed) != nil ||
			len(mixed["images"].([]any)) != 1 || len(mixed["files"].([]any)) != 1 ||
			len(mixed["text"].(string)) == 0 || store.reads.Load() != 5 {
			t.Fatal("explicit read did not preserve text and image outputs")
		}
		text, err = node.SelectedText(ctx)
		if err != nil || len(text) != 1 || text[0] != privateText || store.reads.Load() != 5 {
			t.Fatal("explicit reader re-read instead of reusing its operation result", err)
		}

		node.Files = &attachments.FileAccess{Current: true}
		if res := node.Run(ctx).Final(); res.Status != base.RunStatusFailed || node.SelectedFiles() != nil {
			t.Fatal("authorization failure was treated as an empty kind")
		}
		if loaded, err := node.SelectedImages(ctx); loaded != nil || err != nil || store.reads.Load() != 5 {
			t.Fatal("failed run published the successful image selection or opened an object")
		}
		t.Run("reader parses files into ordinary text output", func(t *testing.T) {
			reader := file_read.Create()
			reader.Operation = file_read.OperationExtract
			reader.IncludeImages, reader.IncludeFiles = new(false), new(true)
			reader.Files, reader.Images = files, images
			before := store.reads.Load()
			res := reader.Run(ctx).Final()
			if res.Status != base.RunStatusSuccess || string(referenceOutputs(t, res)) != `{"text":["`+privateText+`"]}` ||
				store.reads.Load() != before+1 || reader.SelectedFiles() != nil {
				t.Fatalf("expected one extraction and only text output, got %s (%q)", res.Status, res.Error)
			}
			text, err := reader.SelectedText(ctx)
			if err != nil || len(text) != 1 || text[0] != privateText || store.reads.Load() != before+1 {
				t.Fatal("text was not available at node completion or prompt reopened file", err)
			}
			reader.IncludeImages, reader.IncludeFiles = new(true), new(false)
			res = reader.Run(ctx).Final()
			if res.Status != base.RunStatusSuccess || len(res.Outputs.Data) != 1 || res.Outputs.Data[0].Name != "images" ||
				store.reads.Load() != before+1 {
				t.Fatal("image-only reader opened a file or leaked a previous output")
			}
			reader.IncludeFiles, reader.Files = new(true), nil
			res = reader.Run(ctx).Final()
			if res.Status != base.RunStatusSuccess || !bytes.Contains(referenceOutputs(t, res), []byte(`"text":[]`)) {
				t.Fatal("an image-only run should leave an empty text array")
			}
			reader.Images = nil
			res = reader.Run(ctx).Final()
			if res.Status != base.RunStatusSuccess || string(referenceOutputs(t, res)) != `{"images":[],"text":[]}` {
				t.Fatal("an empty turn should return empty image and text arrays")
			}
			for _, out := range res.Outputs.Data {
				if out.Name == "text" && workflow.ResolveTemplate("前{{00112233.text}}后",
					map[string]any{"00112233.text": *out.Value}) != "前后" {
					t.Fatal("empty file text rendered as a nonempty string")
				}
			}
		})
	})
}

func referenceOutputs(t *testing.T, result base.FinalResult) []byte {
	t.Helper()
	values := map[string]any{}
	if result.Outputs != nil {
		for _, field := range result.Outputs.Data {
			if field.Value != nil {
				values[field.Name] = *field.Value
			}
		}
	}
	raw, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
