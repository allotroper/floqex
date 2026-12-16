package model_provider_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider"
)

func TestEmbeddingCompatibility(t *testing.T) {
	for _, protocol := range []string{"openai-responses", "anthropic", "gemini"} {
		if model_provider.Make(protocol, "model") != nil {
			t.Errorf("chat protocol %s exposed as embedding", protocol)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		if r.URL.Path != "/v1/embeddings" || r.Header.Get("Authorization") != "Bearer fixture" || json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("unexpected embedding request")
		}
		switch body.Model {
		case "valid":
			fmt.Fprint(w, `{"data":[{"embedding":[0.25,0.5]}]}`)
		case "empty":
			fmt.Fprint(w, `{"data":[]}`)
		default:
			t.Error("unexpected embedding model")
		}
	}))
	defer server.Close()
	cfg := model_provider.RuntimeConfig{Host: server.URL + "/v1/", SecretKey: "fixture"}
	p := model_provider.Make("openai", "valid", cfg)
	if p == nil || model_provider.ProviderToName(p) != "openai" {
		t.Fatal("legacy provider unavailable")
	}
	vector, err := p.TextEmbedding("sample")
	if err != nil || len(vector) != 2 || vector[1] != 0.5 {
		t.Fatalf("unexpected embedding result: %v", err)
	}
	if _, err := model_provider.Make("openai", "empty", cfg).TextEmbedding("sample"); err == nil {
		t.Error("accepted empty embeddings")
	}
}
