package rerank_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/rerank"
)

func TestRerankResponseFormats(t *testing.T) {
	const items = `[{"index":0,"relevance_score":0.2},{"index":1,"relevance_score":0.86,"document":{"text":"ignored"}}]`
	for _, tt := range []struct {
		name, response string
		wantResults    bool
		wantError      bool
	}{
		{name: "top_level", response: `{"results":` + items + `}`, wantResults: true},
		{name: "nested_output", response: `{"output":{"results":` + items + `},"usage":{"total_tokens":20}}`, wantResults: true},
		{name: "explicit_empty", response: `{"output":{"results":[]}}`},
		{name: "missing_results", response: `{"output":{}}`, wantError: true},
		{name: "invalid_index", response: `{"results":[{"index":5,"relevance_score":0.86}]}`, wantError: true},
		{name: "missing_score", response: `{"results":[{"index":0}]}`, wantError: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var input struct {
					Model     string
					Query     string
					Documents []string
					TopN      int `json:"top_n"`
				}
				if r.Method != http.MethodPost || r.URL.Path != "/v1/rerank" ||
					r.Header.Get("Authorization") != "Bearer fixture" {
					t.Errorf("unexpected rerank method, path or authorization")
				}
				if err := json.NewDecoder(r.Body).Decode(&input); err != nil ||
					input.Model != "model" || input.Query != "query" || len(input.Documents) != 2 || input.TopN != 1 {
					t.Errorf("unexpected rerank body: %+v (%v)", input, err)
				}
				fmt.Fprint(w, tt.response)
			}))
			defer server.Close()

			docs := []document.Document{{PageContent: "first"}, {PageContent: "second"}}
			got, err := rerank.NewClient(server.URL+"/v1/", "fixture").RerankDocuments("query", docs, "model", 1)
			if tt.wantError {
				if err == nil {
					t.Fatal("invalid rerank response was accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !tt.wantResults {
				if len(got) != 0 {
					t.Fatalf("expected an empty result, got %d docs", len(got))
				}
				return
			}
			if len(got) != 1 || got[0].PageContent != "second" || got[0].MetaData.Score == nil || *got[0].MetaData.Score != 0.86 {
				t.Fatalf("expected original second document with score 0.86 as top result, got %+v", got)
			}
		})
	}
}
