package dataset_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	pb "github.com/allotroper/floqex/microservice/app/rpc/pb/server/dataset"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestProbeDashScopeTextRetrieval(t *testing.T) {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data struct {
			Model      string
			Input      json.RawMessage
			Parameters struct {
				TopN            int   `json:"top_n"`
				ReturnDocuments *bool `json:"return_documents"`
			}
		}
		if json.NewDecoder(r.Body).Decode(&data) != nil || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("invalid DashScope probe request")
		}
		switch r.URL.Path {
		case "/relay/compatible-mode/v1/embeddings":
			var input []string
			if json.Unmarshal(data.Input, &input) != nil || len(input) != 1 || input[0] == "" || data.Model != "text-embedding-v4" {
				t.Error("expected one synthetic input in compatible embedding request")
			}
			fmt.Fprint(w, `{"data":[{"index":0,"embedding":[0.25,0.5]}]}`)
		case "/relay/api/v1/services/rerank/text-rerank/text-rerank":
			var input struct {
				Query     string
				Documents []string
			}
			if json.Unmarshal(data.Input, &input) != nil || input.Query == "" || len(input.Documents) != 2 ||
				data.Parameters.TopN != 1 || data.Parameters.ReturnDocuments == nil || *data.Parameters.ReturnDocuments {
				t.Error("invalid native DashScope rerank probe payload")
			}
			if data.Model == "bad" {
				fmt.Fprint(w, `{"code":"BadModel","message":"private provider details"}`)
				return
			}
			fmt.Fprint(w, `{"output":{"results":[{"index":0,"relevance_score":0.98}]}}`)
		default:
			t.Errorf("unexpected endpoint: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer model.Close()
	client := imageTestClient(t)
	for _, tc := range []struct {
		kind, model string
		hostSuffix  string
		want        codes.Code
	}{
		{"text-embedding", "text-embedding-v4", "/api/v1", codes.OK},
		{"reranker", "gte-rerank-v2", "/compatible-mode/v1", codes.OK},
		{"reranker", "bad", "", codes.Unavailable},
		{"multimodal-embedding", "bad", "", codes.InvalidArgument},
	} {
		reply, err := client.ProbeTextRetrieval(t.Context(), &pb.ProbeTextRetrievalRequest{
			Host: model.URL + "/relay" + tc.hostSuffix, SecretKey: "fixture", Model: tc.model, ModelType: tc.kind,
		})
		if status.Code(err) != tc.want || tc.want == codes.OK && !reply.GetReady() {
			t.Fatalf("probe %s/%s: %v, %v", tc.kind, tc.model, reply, err)
		}
		if err != nil && status.Convert(err).Message() == "private provider details" {
			t.Fatal("provider error details escaped the probe")
		}
	}
}
