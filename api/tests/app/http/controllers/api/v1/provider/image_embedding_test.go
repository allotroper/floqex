package provider_test

import (
	"context"
	"testing"

	"github.com/allotroper/floqex/api/app/models/core_provider"
	svc "github.com/allotroper/floqex/api/app/services/provider"
)

func TestImageEmbeddingProvider(t *testing.T) {
	r := setup(t)
	var provider core_provider.CoreProvider
	const models = `,"models":[{"model_name":"qwen3-vl-embedding","model_type":"multimodal-embedding","dimension":1024}]`
	call(t, r, "POST", providers, payload("openai", host, "fixture-key", models), 422, nil)
	call(t, r, "POST", providers, payload("dashscope", host, "fixture-key",
		`,"models":[{"model_name":"qwen3-vl-embedding","model_type":"multimodal-embedding","dimension":1023}]`), 422, nil)
	call(t, r, "POST", providers, payload("dashscope", host, "fixture-key", models), 201, &provider)
	if len(provider.Models) != 1 || provider.Models[0].ConfigsData["dimension"] != float64(1024) {
		t.Fatal("multimodal dimension was not persisted")
	}
	model := provider.Models[0]
	path := providers + "/" + provider.ID + "/models/" + model.ID
	call(t, r, "PUT", path, `{"model":{"model_name":"qwen3-vl-embedding","model_type":"multimodal-embedding"}}`, 200, nil)
	var eligible []core_provider.CoreProvider
	call(t, r, "GET", providers+"?model_type=multimodal-embedding", "", 200, &eligible)
	if len(eligible) != 1 || len(eligible[0].Models) != 1 {
		t.Fatal("eligible model was not listed")
	}
	call(t, r, "GET", providers+"?model_type=text-embedding", "", 200, &eligible)
	if len(eligible) != 0 {
		t.Fatal("image model listed as a text embedder")
	}
	profile, err := svc.ResolveImageEmbedding(context.Background(), provider.WorkspaceId, provider.ID, model.ID)
	if err != nil || profile.GetDimension() != 1024 || profile.GetHost() != host {
		t.Fatalf("unexpected profile (error %v)", err)
	}
	if _, err := svc.ResolveImageEmbedding(context.Background(), "100000000000002", provider.ID, model.ID); err == nil {
		t.Fatal("cross-workspace model was available")
	}
	call(t, r, "PUT", path, `{"model":{"model_name":"qwen3-vl-embedding","model_type":"multimodal-embedding","dimension":1024},"is_available":false}`, 200, nil)
	if _, err := svc.ResolveImageEmbedding(context.Background(), provider.WorkspaceId, provider.ID, model.ID); err == nil {
		t.Fatal("disabled model was available")
	}
}
