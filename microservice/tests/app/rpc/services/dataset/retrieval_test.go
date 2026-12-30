package dataset_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	pb "github.com/allotroper/floqex/microservice/app/rpc/pb/server/dataset"
	"github.com/allotroper/floqex/microservice/app/rpc/services/dataset"
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/knowledge"
	"github.com/allotroper/floqex/microservice/library/deepcore/retrieval"
	"github.com/allotroper/floqex/microservice/library/deepcore/store"
	"github.com/allotroper/floqex/microservice/library/vector"
	"github.com/weaviate/weaviate-go-client/v4/weaviate"
)

func TestSearchSegmentsRerankScoreThreshold(t *testing.T) {
	var rerankCalls atomic.Int32
	server := httptest.NewServer(rerankDependencies(t, &rerankCalls))
	t.Cleanup(server.Close)
	t.Setenv("VECTOR_DRIVER", "weaviate")

	client, err := weaviate.NewClient(weaviate.Config{Scheme: "http", Host: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	previous := vector.WeaviateStore
	vector.WeaviateStore = vector.Weaviate{Client: client}
	t.Cleanup(func() { vector.WeaviateStore = previous })

	ds := store.Dataset{
		ID: "fixture", Collection: store.Collection{Name: "Fixture"}, IndexingMethod: store.IndexingMethodExpensive,
		Provider: "openai", Model: "text-embedding-3-large", ProviderHost: server.URL + "/v1", ProviderSecret: "fixture",
	}
	service := &dataset.Service{}
	model := "fixture-reranker"
	for _, tt := range []struct {
		name        string
		method      string
		rerank      bool
		thresholdOn bool
		threshold   float64
		topK        int
		wantIDs     []string
	}{
		{"hybrid_original_query", retrieval.HybridSearch, true, true, 0.2, 3, []string{"answer", "background"}},
		{"semantic_uses_model_score", retrieval.SemanticSearch, true, true, 0.3, 3, []string{"answer"}},
		{"keywords_use_model_score", retrieval.KeywordsSearch, true, true, 0.3, 3, []string{"answer"}},
		{"score_on_boundary", retrieval.HybridSearch, true, true, 0.28, 3, []string{"answer", "background"}},
		{"all_below_threshold", retrieval.HybridSearch, true, true, 0.9, 3, nil},
		{"threshold_disabled", retrieval.HybridSearch, true, false, 0.9, 3, []string{"answer", "background"}},
		{"respects_top_k", retrieval.HybridSearch, true, true, 0.2, 1, []string{"answer"}},
		{"linear_keeps_its_threshold", retrieval.HybridSearch, false, true, 0.5, 3, []string{"answer"}},
		{"semantic_without_rerank", retrieval.SemanticSearch, false, true, 0.2, 3, nil},
		{"keywords_without_rerank", retrieval.KeywordsSearch, false, true, 0.2, 3, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rm := knowledge.RetrievalMethod{
				SearchMethod: tt.method, TopK: tt.topK, RerankEnable: tt.rerank,
				RerankModel: &model, ScoreThresholdEnable: tt.thresholdOn, ScoreThreshold: &tt.threshold,
			}
			dsJSON, err := json.Marshal(ds)
			if err != nil {
				t.Fatal(err)
			}
			methodJSON, err := json.Marshal(rm)
			if err != nil {
				t.Fatal(err)
			}
			before := rerankCalls.Load()
			request := &pb.SearchSegmentsRequest{
				Dataset: string(dsJSON), Query: "fixture question",
				RetrievalMethod: string(methodJSON), SegmentType: "segment",
			}
			found, err := service.SearchSegments(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			assertRetrievedIDs(t, found.Results, tt.wantIDs, tt.rerank)

			hits, err := service.HitTesting(context.Background(), &pb.HitTestingRequest{
				Dataset: request.Dataset, Query: request.Query, RetrievalMethod: request.RetrievalMethod,
			})
			if err != nil {
				t.Fatal(err)
			}
			assertRetrievedIDs(t, hits.Results, tt.wantIDs, tt.rerank)
			wantCalls := int32(0)
			if tt.rerank {
				wantCalls = 2
			}
			if got := rerankCalls.Load() - before; got != wantCalls {
				t.Fatalf("rerank calls = %d, want %d", got, wantCalls)
			}
		})
	}
}

func assertRetrievedIDs(t *testing.T, raw string, want []string, rerank bool) {
	t.Helper()
	var docs []document.Document
	if err := json.Unmarshal([]byte(raw), &docs); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, doc := range docs {
		id := doc.MetaData.DocumentId
		ids = append(ids, id)
		if doc.PageContent != "fixture "+id {
			t.Fatalf("index mapped to wrong source content: %q", doc.PageContent)
		}
		if rerank {
			expected := map[string]float32{"answer": 0.86, "background": 0.28}[id]
			if doc.MetaData.Score == nil || *doc.MetaData.Score != expected {
				t.Fatalf("result %s should carry reranker score %.2f", id, expected)
			}
		}
	}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("retrieved IDs = %v, want %v", ids, want)
	}
}

func rerankDependencies(t *testing.T, calls *atomic.Int32) http.Handler {
	const schema = `{"class":"Fixture","properties":[{"name":"source_text"},{"name":"source"},{"name":"start_index"},{"name":"segment_type"},{"name":"keywords"},{"name":"document_id"},{"name":"document_hash"}]}`
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/.well-known/ready":
			w.WriteHeader(http.StatusOK)
		case "/v1/meta":
			fmt.Fprint(w, `{"version":"1.21.2"}`)
		case "/v1/schema/Fixture", "/v1/schema/Fixture/exists":
			fmt.Fprint(w, schema)
		case "/v1/embeddings":
			fmt.Fprint(w, `{"data":[{"embedding":[0.25,0.5]}]}`)
		case "/v1/graphql":
			var input struct{ Query string }
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
				http.Error(w, "invalid query", http.StatusBadRequest)
				return
			}
			// Both recall scores are below 0.2, but the rerank model will score them above it.
			scores := [2]string{`{"score":"0.1"}`, `{"score":"0.05"}`}
			if strings.Contains(input.Query, "nearVector") {
				scores = [2]string{`{"distance":0.9}`, `{"distance":0.95}`}
			}
			fmt.Fprintf(w, `{"data":{"Get":{"Fixture":[
				{"document_id":"answer","source_text":"fixture answer","_additional":%s},
				{"document_id":"background","source_text":"fixture background","_additional":%s}
			]}}}`, scores[0], scores[1])
		case "/v1/rerank":
			calls.Add(1)
			var input struct {
				Query     string
				Model     string
				Documents []string
			}
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil ||
				input.Query != "fixture question" || input.Model != "fixture-reranker" || len(input.Documents) != 2 {
				t.Errorf("unexpected rerank request: %+v (%v)", input, err)
				http.Error(w, "invalid request", http.StatusBadRequest)
				return
			}
			answer, background := 0, 1
			if input.Documents[0] == "fixture background" {
				answer, background = 1, 0
			}
			// The endpoint wraps results and may return more than top_n.
			fmt.Fprintf(w, `{"output":{"results":[{"index":%d,"relevance_score":0.28},{"index":%d,"relevance_score":0.86}]}}`, background, answer)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})
}

func TestSearchSegmentsWithIndependentDashScopeReranker(t *testing.T) {
	var fallbackCalls, dashScopeCalls atomic.Int32
	dependencies := httptest.NewServer(rerankDependencies(t, &fallbackCalls))
	defer dependencies.Close()
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dashScopeCalls.Add(1)
		var request struct {
			Model string
			Input struct {
				Query     string
				Documents []string
			}
		}
		if r.URL.Path != "/api/v1/services/rerank/text-rerank/text-rerank" ||
			r.Header.Get("Authorization") != "Bearer rerank-secret" ||
			json.NewDecoder(r.Body).Decode(&request) != nil || request.Model != "fixture-reranker" ||
			request.Input.Query != "fixture question" || len(request.Input.Documents) != 2 {
			t.Error("rerank did not use the separately bound DashScope credentials and protocol")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		answer := 0
		if request.Input.Documents[0] == "fixture background" {
			answer = 1
		}
		fmt.Fprintf(w, `{"output":{"results":[{"index":%d,"relevance_score":0.86}]}}`, answer)
	}))
	defer model.Close()
	t.Setenv("VECTOR_DRIVER", "weaviate")
	vectorClient, err := weaviate.NewClient(weaviate.Config{Scheme: "http", Host: strings.TrimPrefix(dependencies.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	previous := vector.WeaviateStore
	vector.WeaviateStore = vector.Weaviate{Client: vectorClient}
	t.Cleanup(func() { vector.WeaviateStore = previous })
	ds := store.Dataset{
		ID: "fixture", Collection: store.Collection{Name: "Fixture"}, IndexingMethod: store.IndexingMethodExpensive,
		Provider: "openai", Model: "text-embedding-3-large", ProviderHost: dependencies.URL + "/v1", ProviderSecret: "embedding-secret",
		RerankProvider: "dashscope", RerankProviderHost: model.URL + "/compatible-mode/v1", RerankProviderSecret: "rerank-secret",
	}
	modelName := "fixture-reranker"
	rm := knowledge.RetrievalMethod{SearchMethod: retrieval.HybridSearch, TopK: 3, RerankEnable: true, RerankModel: &modelName}
	dsJSON, err := json.Marshal(ds)
	if err != nil {
		t.Fatal(err)
	}
	methodJSON, err := json.Marshal(rm)
	if err != nil {
		t.Fatal(err)
	}
	service := imageTestClient(t)
	found, err := service.SearchSegments(t.Context(), &pb.SearchSegmentsRequest{
		Dataset: string(dsJSON), Query: "fixture question", RetrievalMethod: string(methodJSON), SegmentType: "segment",
	})
	if err != nil {
		t.Fatal(err)
	}
	assertRetrievedIDs(t, found.Results, []string{"answer"}, true)
	if dashScopeCalls.Load() != 1 || fallbackCalls.Load() != 0 {
		t.Fatal("retrieval ignored the DashScope rerank configuration")
	}
}
