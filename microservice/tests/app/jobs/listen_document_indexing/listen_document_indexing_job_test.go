package listen_document_indexing_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/allotroper/floqex/microservice/app/define"
	"github.com/allotroper/floqex/microservice/app/jobs/listen_document_indexing"
	"github.com/allotroper/floqex/microservice/app/rpc/pb/client/callback"
	"github.com/allotroper/floqex/microservice/library/deepcore/extractor"
	"github.com/allotroper/floqex/microservice/library/deepcore/knowledge"
	"github.com/allotroper/floqex/microservice/library/deepcore/store"
	appgrpc "github.com/allotroper/floqex/microservice/library/grpc"
	"github.com/allotroper/floqex/microservice/library/logger"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func TestDocumentIndexingStopsBeforeEmptyWrite(t *testing.T) {
	const marker = "floqex-indexing-marker"
	dir := t.TempDir()
	t.Setenv("DEEPCORE_DISK_DRIVER", "local")
	t.Setenv("STORAGE_LOCAL_PATH", dir)
	oldLogger := logger.Logger
	logger.Logger = zap.NewNop()
	t.Cleanup(func() { logger.Logger = oldLogger })

	failed := []string{"parsing", "failed"}
	done := []string{"parsing", "create", "indexing", "segments-indexing", "done"}
	for _, tc := range []struct {
		name, content, mode, reject string
		want                        []string
	}{
		{"missing-file", "", knowledge.ModeAutomatic, "", failed},
		{"blank", " \n\t", knowledge.ModeAutomatic, "", failed},
		{"invalid-rule", marker, knowledge.ModeManual, "", failed},
		{"empty-after-cleaning", "###", knowledge.ModeAutomatic, "", failed},
		{"callback-rejected", marker, knowledge.ModeAutomatic, "parsing", []string{"parsing"}},
		{"write-rejected", marker, knowledge.ModeAutomatic, "create", []string{"parsing", "create", "failed"}},
		{"valid", marker, knowledge.ModeAutomatic, "", done},
		{"converted-markdown", "## 扫描页\n\n" + marker, knowledge.ModeAutomatic, "", done},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, name, ext, mime := tc.name+".txt", tc.name+".txt", "txt", "text/plain"
			if tc.name == "converted-markdown" {
				// PrepareUpload keeps the original filename when it queues the converted object.
				path, name, ext, mime = "original.pdf.123.v1.md", "original.pdf", "md", "text/markdown"
			}
			if tc.content != "" {
				if err := os.WriteFile(filepath.Join(dir, path), []byte(tc.content), 0600); err != nil {
					t.Fatal(err)
				}
			}

			// Intercept generated gRPC calls before transport, including any unexpected writes.
			var calls []string
			record := func(_ context.Context, method string, req, reply any, _ *grpc.ClientConn, _ grpc.UnaryInvoker, _ ...grpc.CallOption) error {
				switch r := req.(type) {
				case *callback.UpdateDocumentStatusRequest:
					if r.DocumentId != "doc" || r.UserId != "owner" {
						t.Fatal("status callback missing document or owner")
					}
					calls = append(calls, r.Status)
				case *callback.CreateDocumentSegmentsRequest:
					calls = append(calls, "create")
					var segments []store.Segment
					if err := json.Unmarshal([]byte(r.Segments), &segments); err != nil || len(segments) != 1 || !strings.Contains(segments[0].Content, marker) {
						t.Error("unexpected segment payload")
					}
				case *callback.UpdateDocumentSegmentsStatusRequest:
					calls = append(calls, "segments-"+r.Status)
				default:
					t.Fatalf("unexpected RPC %s", method)
				}
				if calls[len(calls)-1] == tc.reject {
					reply.(*callback.CommonResponse).Status = define.ResponseStatusFail
				} else {
					reply.(*callback.CommonResponse).Status = define.ResponseStatusSuccess
				}
				return nil
			}
			conn, err := grpc.NewClient("passthrough:///callback", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithUnaryInterceptor(record))
			if err != nil {
				t.Fatal(err)
			}
			original := appgrpc.Connection
			appgrpc.Connection = conn
			t.Cleanup(func() {
				appgrpc.Connection = original
				conn.Close()
			})

			job := listen_document_indexing.ListenDocumentIndexingJob{
				UserId:  "owner",
				Dataset: store.Dataset{ID: "dataset"},
				Document: store.Document{
					ID:          "doc",
					DataSource:  knowledge.DataSource{SourceType: extractor.StorageUploadStorage},
					UploadFile:  extractor.UploadFile{Path: path, Name: name, Extension: ext, MimeType: &mime, FileSize: int64(len(tc.content))},
					ProcessRule: store.ProcessRule{Rule: knowledge.ProcessRule{Mode: tc.mode}},
				},
			}
			job.Handle()

			if !slices.Equal(calls, tc.want) {
				t.Fatalf("callbacks = %v, want %v", calls, tc.want)
			}
		})
	}
}
