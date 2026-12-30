package dataset_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	pb "github.com/allotroper/floqex/microservice/app/rpc/pb/server/dataset"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestMultimodalRerankProbe(t *testing.T) {
	const nativePath = "/api/v1/services/rerank/text-rerank/text-rerank"
	ctx := t.Context()
	client := imageTestClient(t)
	valid := `{"output":{"results":[{"index":0,"relevance_score":0.94},{"index":1,"relevance_score":0.15}]}}`
	for _, tc := range []struct {
		name     string
		status   int
		response string
		want     codes.Code
	}{
		{"real-shaped results", http.StatusOK, valid, codes.OK},
		{"text-only provider", http.StatusBadRequest, `{"message":"fixture-key may not see this"}`, codes.Unavailable},
		{"provider error envelope", http.StatusOK, `{"code":"InternalError"}`, codes.Unavailable},
		{"duplicate candidate", http.StatusOK, `{"output":{"results":[{"index":0,"relevance_score":0.94},{"index":0,"relevance_score":0.15}]}}`, codes.Unavailable},
		{"missing score", http.StatusOK, `{"output":{"results":[{"index":0,"relevance_score":0.94},{"index":1}]}}`, codes.Unavailable},
		{"out-of-range index", http.StatusOK, `{"output":{"results":[{"index":2,"relevance_score":0.94},{"index":1,"relevance_score":0.15}]}}`, codes.Unavailable},
		{"out-of-range score", http.StatusOK, `{"output":{"results":[{"index":0,"relevance_score":1.94},{"index":1,"relevance_score":0.15}]}}`, codes.Unavailable},
		{"short result", http.StatusOK, `{"output":{"results":[{"index":0,"relevance_score":0.94}]}}`, codes.Unavailable},
		{"external redirect", http.StatusTemporaryRedirect, "", codes.Unavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/gateway"+nativePath ||
					r.Header.Get("Authorization") != "Bearer fixture-key" || r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("unexpected provider request method, path or headers: %s %s", r.Method, r.URL.Path)
				}
				var body struct {
					Model string
					Input struct {
						Query     map[string]string
						Documents []map[string]string
					}
					Parameters struct {
						TopN            int   `json:"top_n"`
						ReturnDocuments *bool `json:"return_documents"`
					}
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "qwen3-vl-rerank" ||
					body.Input.Query["text"] == "" || len(body.Input.Query) != 1 || len(body.Input.Documents) != 2 ||
					body.Input.Documents[1]["text"] == "" || len(body.Input.Documents[1]) != 1 ||
					body.Parameters.TopN != 2 || body.Parameters.ReturnDocuments == nil || *body.Parameters.ReturnDocuments {
					t.Error("invalid native rerank probe body")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				data, isPNG := strings.CutPrefix(body.Input.Documents[0]["image"], "data:image/png;base64,")
				imageBody, err := base64.StdEncoding.DecodeString(data)
				cfg, imageErr := png.DecodeConfig(bytes.NewReader(imageBody))
				if !isPNG || err != nil || imageErr != nil || cfg.Width != 64 || cfg.Height != 64 || len(body.Input.Documents[0]) != 1 {
					t.Error("probe did not send a valid PNG candidate")
				}
				if tc.status == http.StatusTemporaryRedirect {
					w.Header().Set("Location", "/redirect-destination")
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.response)
			}))
			defer gateway.Close()
			for _, host := range []string{gateway.URL + "/gateway/api/v1", gateway.URL + "/gateway" + nativePath} {
				resp, err := client.ProbeMultimodalRerank(ctx, &pb.ProbeMultimodalRerankRequest{Profile: &pb.MultimodalRerankProfile{
					Host: host, SecretKey: "fixture-key", Model: "qwen3-vl-rerank",
				}})
				if status.Code(err) != tc.want || resp.GetReady() != (tc.want == codes.OK) || strings.Contains(status.Convert(err).Message(), "fixture-key") {
					t.Fatalf("unexpected readiness or unsafe error: code %s, ready %v", status.Code(err), resp.GetReady())
				}
			}
		})
	}

	for _, profile := range []*pb.MultimodalRerankProfile{
		nil,
		{Host: "ftp://example.invalid", SecretKey: "fixture-key", Model: "qwen3-vl-rerank"},
		{Host: "https://example.invalid?token=bad", SecretKey: "fixture-key", Model: "qwen3-vl-rerank"},
		{Host: "https://example.invalid", SecretKey: "", Model: "qwen3-vl-rerank"},
	} {
		resp, err := client.ProbeMultimodalRerank(ctx, &pb.ProbeMultimodalRerankRequest{Profile: profile})
		if status.Code(err) != codes.InvalidArgument || resp.GetReady() {
			t.Fatalf("invalid profile accepted: code %s, ready %v", status.Code(err), resp.GetReady())
		}
	}
}
