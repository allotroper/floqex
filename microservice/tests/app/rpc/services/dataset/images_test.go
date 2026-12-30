package dataset_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/allotroper/floqex/microservice/app/rpc/pb/server/dataset"
	"github.com/allotroper/floqex/microservice/app/rpc/services/dataset"
	"github.com/allotroper/floqex/microservice/library/vector"
	"github.com/google/uuid"
	"github.com/weaviate/weaviate-go-client/v4/weaviate"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func imageTestClient(t *testing.T) pb.DatasetServiceClient {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer(grpc.WaitForHandlers(true))
	pb.RegisterDatasetServiceServer(server, &dataset.Service{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		server.Stop()
		listener.Close()
		<-stopped
	})
	conn, err := grpc.NewClient("passthrough:///dataset",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return pb.NewDatasetServiceClient(conn)
}

func sampleImage(t *testing.T) *pb.ImageBytes {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 64, 64))); err != nil {
		t.Fatal(err)
	}
	return &pb.ImageBytes{MimeType: "image/png", Data: buf.Bytes()}
}

func TestImageRetrieval(t *testing.T) {
	var textCalls, imageCalls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/gateway/api/v1/services/embeddings/multimodal-embedding/multimodal-embedding" ||
			r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer fixture-secret" {
			t.Error("unexpected model request")
		}
		var body struct {
			Model      string
			Input      struct{ Contents []map[string]string }
			Parameters struct {
				Dimension    int
				EnableFusion *bool `json:"enable_fusion"`
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "fixture-embedding" ||
			len(body.Input.Contents) != 1 || len(body.Input.Contents[0]) != 1 ||
			body.Parameters.Dimension != 3 || body.Parameters.EnableFusion == nil || *body.Parameters.EnableFusion {
			t.Error("invalid native embedding payload")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		entry := body.Input.Contents[0]
		modality := "text"
		switch {
		case entry["text"] == "blue" || entry["text"] == "A blue square":
			textCalls.Add(1)
		case strings.HasPrefix(entry["image"], "data:image/png;base64,"):
			imageCalls.Add(1)
			modality = "vl"
		default:
			t.Error("unexpected embedding input")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		fmt.Fprintf(w, `{"output":{"embeddings":[{"index":0,"type":%q,"embedding":[0.4,0.5,0.6]}]}}`, modality)
	}))
	defer model.Close()

	var state struct {
		sync.Mutex
		class      string
		id         string
		profile    string
		graphError bool
	}
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state.Lock()
		defer state.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v1/meta":
			io.WriteString(w, `{"version":"1.26.4"}`)
		case strings.HasPrefix(r.URL.Path, "/v1/schema/") && r.Method == http.MethodGet:
			if state.class == "" || r.URL.Path != "/v1/schema/"+state.class {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			fmt.Fprintf(w, `{"class":%q,"vectorizer":"none","vectorIndexConfig":{"distance":"cosine"}}`, state.class)
		case r.URL.Path == "/v1/schema" && r.Method == http.MethodPost:
			var body struct {
				Class, Vectorizer string
				VectorIndexConfig map[string]string
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !strings.HasPrefix(body.Class, "DatasetImages_") ||
				body.Vectorizer != "none" || body.VectorIndexConfig["distance"] != "cosine" {
				t.Error("invalid image collection")
			}
			state.class = body.Class
			io.WriteString(w, "{}")
		case r.Method == http.MethodHead && strings.HasPrefix(r.URL.Path, "/v1/objects/"):
			if state.id == "" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if !strings.HasSuffix(r.URL.Path, "/"+state.id) {
				t.Error("replayed version used a different ID")
			}
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/v1/objects" && r.Method == http.MethodPost ||
			strings.HasPrefix(r.URL.Path, "/v1/objects/") && r.Method == http.MethodPut:
			var body struct {
				Class, ID  string
				Properties map[string]string
				Vector     []float32
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ID == "" || body.Class != state.class ||
				body.Properties["image_id"] != "image1" || body.Properties["image_version"] != "version1" ||
				len(body.Properties["embedding_profile"]) != 64 || len(body.Vector) != 3 {
				t.Error("invalid indexed image")
			}
			state.id = body.ID
			state.profile = body.Properties["embedding_profile"]
			io.WriteString(w, "{}")
		case r.URL.Path == "/v1/graphql":
			var body struct{ Query string }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !strings.Contains(body.Query, "nearVector") ||
				!strings.Contains(body.Query, state.class) || !strings.Contains(body.Query, state.profile) {
				t.Error("search did not isolate image embedding profile")
			}
			if state.graphError {
				io.WriteString(w, `{"errors":[{"message":"upstream fixture response must be hidden"}]}`)
				return
			}
			fmt.Fprintf(w, `{"data":{"Get":{%q:[{"image_id":"image1","image_version":"version1","_additional":{"distance":0.4}}]}}}`, state.class)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v1/objects/"):
			if state.id == "" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if !strings.HasSuffix(r.URL.Path, "/"+state.id) {
				t.Error("delete used a different version ID")
			}
			state.id = ""
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/schema/"+state.class:
			state.class = ""
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected vector request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer store.Close()

	client, err := weaviate.NewClient(weaviate.Config{Host: strings.TrimPrefix(store.URL, "http://"), Scheme: "http"})
	if err != nil {
		t.Fatal(err)
	}
	original := vector.WeaviateStore.Client
	vector.WeaviateStore.Client = client
	t.Cleanup(func() { vector.WeaviateStore.Client = original })
	service := imageTestClient(t)
	profile := &pb.ImageEmbeddingProfile{Host: model.URL + "/gateway/v1", SecretKey: "fixture-secret", Model: "fixture-embedding", Dimension: 3}
	query := &pb.SearchImagesRequest{DatasetId: "dataset1", Profile: profile, Query: &pb.SearchImagesRequest_Text{Text: " blue "}, TopK: 5}

	empty, err := service.SearchImages(t.Context(), query)
	if err != nil || len(empty.GetHits()) != 0 || textCalls.Load() != 0 {
		t.Fatalf("missing collection must be empty without model call: %v", err)
	}
	ready, err := service.ProbeImageEmbedding(t.Context(), &pb.ProbeImageEmbeddingRequest{Profile: profile})
	if err != nil || !ready.GetReady() || textCalls.Load() != 1 || imageCalls.Load() != 1 {
		t.Fatalf("probe must test both modalities: %v", err)
	}
	image := sampleImage(t)
	index := &pb.IndexImageRequest{DatasetId: "dataset1", ImageId: "image1", Version: "version1", Profile: profile, Image: image}
	for range 2 {
		result, err := service.IndexImage(t.Context(), index)
		if err != nil || !result.GetIndexed() {
			t.Fatalf("index failed: %v", err)
		}
	}
	hits, err := service.SearchImages(t.Context(), query)
	if err != nil || len(hits.GetHits()) != 1 || hits.Hits[0].ImageId != "image1" ||
		hits.Hits[0].Version != "version1" || hits.Hits[0].Score != 0.8 {
		t.Fatalf("text query result %v: %v", hits, err)
	}
	query.Query = &pb.SearchImagesRequest_Image{Image: image}
	threshold := 0.81
	query.ScoreThreshold = &threshold
	hits, err = service.SearchImages(t.Context(), query)
	if err != nil || len(hits.GetHits()) != 0 || imageCalls.Load() != 4 {
		t.Fatalf("image query threshold: %v, %v", hits, err)
	}
	state.Lock()
	state.graphError = true
	state.Unlock()
	if _, err := service.SearchImages(t.Context(), query); status.Code(err) != codes.Unavailable ||
		strings.Contains(err.Error(), "upstream fixture") {
		t.Fatalf("vector search failure must return a sanitized error: %v", err)
	}
	deleteImage := &pb.DeleteImagesRequest{DatasetId: "dataset1", ImageId: "image1", Version: "version1"}
	for range 2 {
		result, err := service.DeleteImages(t.Context(), deleteImage)
		if err != nil || !result.GetDeleted() {
			t.Fatalf("version delete failed: %v", err)
		}
	}
	result, err := service.DeleteImages(t.Context(), &pb.DeleteImagesRequest{DatasetId: "dataset1"})
	if err != nil || !result.GetDeleted() {
		t.Fatalf("collection delete failed: %v", err)
	}
}

func TestInvalidImageEmbeddingResponse(t *testing.T) {
	for _, tc := range []struct{ name, response string }{
		{"wrong dimension", `{"output":{"embeddings":[{"index":0,"type":"text","embedding":[0.5]}]}}`},
		{"wrong index", `{"output":{"embeddings":[{"index":1,"type":"text","embedding":[0.5,0.4]}]}}`},
		{"wrong modality", `{"output":{"embeddings":[{"index":0,"type":"image","embedding":[0.5,0.4]}]}}`},
		{"null vector component", `{"output":{"embeddings":[{"index":0,"type":"text","embedding":[0.5,null]}]}}`},
		{"zero vector", `{"output":{"embeddings":[{"index":0,"type":"text","embedding":[0,0]}]}}`},
		{"body error", `{"code":"ProviderError","message":"fixture secret echoed by model"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, tc.response)
			}))
			defer model.Close()
			service := &dataset.Service{}
			profile := &pb.ImageEmbeddingProfile{Host: model.URL, Model: "fixture", Dimension: 2}
			if _, err := service.ProbeImageEmbedding(t.Context(), &pb.ProbeImageEmbeddingRequest{Profile: profile}); status.Code(err) != codes.Unavailable ||
				strings.Contains(err.Error(), "fixture secret") {
				t.Fatalf("invalid embedding must return a sanitized error: %v", err)
			}
		})
	}
}

// TestImageRetrievalWeaviate exercises the real Weaviate API with a local
// embedding fixture. Point it only at an isolated loopback Weaviate instance.
func TestImageRetrievalWeaviate(t *testing.T) {
	host := os.Getenv("FLOQEX_TEST_IMAGE_WEAVIATE_HOST")
	if host == "" {
		t.Skip("set FLOQEX_TEST_IMAGE_WEAVIATE_HOST to an isolated loopback Weaviate host:port")
	}
	hostname, _, err := net.SplitHostPort(host)
	if err != nil || hostname != "127.0.0.1" {
		t.Fatal("expected an isolated Weaviate at 127.0.0.1:port")
	}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input struct{ Contents []map[string]string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Input.Contents) != 1 {
			t.Error("invalid embedding request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		entry := body.Input.Contents[0]
		modality, blue := "text", entry["text"] == "blue square"
		if raw := entry["image"]; raw != "" {
			data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(raw, "data:image/png;base64,"))
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			picture, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			red, _, blueChannel, _ := picture.At(0, 0).RGBA()
			blue = blueChannel > red
			modality = "image"
		}
		embedding := "[1,0,0]"
		if blue {
			embedding = "[0,0,1]"
		}
		fmt.Fprintf(w, `{"output":{"embeddings":[{"index":0,"type":%q,"embedding":%s}]}}`, modality, embedding)
	}))
	defer model.Close()

	store, err := weaviate.NewClient(weaviate.Config{Host: host, Scheme: "http", StartupTimeout: 15 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	original := vector.WeaviateStore.Client
	vector.WeaviateStore.Client = store
	t.Cleanup(func() { vector.WeaviateStore.Client = original })
	service := imageTestClient(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	datasetID := uuid.NewString()
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		if _, err := service.DeleteImages(cleanupCtx, &pb.DeleteImagesRequest{DatasetId: datasetID}); err != nil {
			t.Errorf("cleanup failed: %v", err)
		}
	})

	profile := &pb.ImageEmbeddingProfile{Host: model.URL, Model: "fixture-embedding", Dimension: 3}
	makeImage := func(pixel color.RGBA) *pb.ImageBytes {
		t.Helper()
		picture := image.NewRGBA(image.Rect(0, 0, 64, 64))
		picture.SetRGBA(0, 0, pixel)
		var buf bytes.Buffer
		if err := png.Encode(&buf, picture); err != nil {
			t.Fatal(err)
		}
		return &pb.ImageBytes{MimeType: "image/png", Data: buf.Bytes()}
	}
	red, blue := makeImage(color.RGBA{R: 255, A: 255}), makeImage(color.RGBA{B: 255, A: 255})
	for _, test := range []struct {
		id      string
		payload *pb.ImageBytes
	}{{"red", red}, {"blue", blue}, {"blue", blue}} {
		result, err := service.IndexImage(ctx, &pb.IndexImageRequest{
			DatasetId: datasetID, ImageId: test.id, Version: "1", Profile: profile, Image: test.payload,
		})
		if err != nil || !result.GetIndexed() {
			t.Fatalf("index %s: %v", test.id, err)
		}
	}
	query := &pb.SearchImagesRequest{DatasetId: datasetID, Profile: profile, TopK: 5}
	query.Query = &pb.SearchImagesRequest_Text{Text: "blue square"}
	results, err := service.SearchImages(ctx, query)
	if err != nil || len(results.GetHits()) != 2 || results.Hits[0].ImageId != "blue" || results.Hits[0].Score != 1 {
		t.Fatalf("text search hits %v: %v", results, err)
	}
	query.Query = &pb.SearchImagesRequest_Image{Image: red}
	results, err = service.SearchImages(ctx, query)
	if err != nil || len(results.GetHits()) != 2 || results.Hits[0].ImageId != "red" || results.Hits[0].Score != 1 {
		t.Fatalf("image search hits %v: %v", results, err)
	}
	if _, err := service.DeleteImages(ctx, &pb.DeleteImagesRequest{DatasetId: datasetID, ImageId: "red", Version: "1"}); err != nil {
		t.Fatal(err)
	}
	results, err = service.SearchImages(ctx, query)
	if err != nil || len(results.GetHits()) != 1 || results.Hits[0].ImageId != "blue" {
		t.Fatalf("scoped delete search hits %v: %v", results, err)
	}
	if _, err := service.DeleteImages(ctx, &pb.DeleteImagesRequest{DatasetId: datasetID}); err != nil {
		t.Fatal(err)
	}
	results, err = service.SearchImages(ctx, query)
	if err != nil || len(results.GetHits()) != 0 {
		t.Fatalf("deleted dataset search hits %v: %v", results, err)
	}
}
