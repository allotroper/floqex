package provider_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/app/models/core_provider"
	datasetpb "github.com/allotroper/floqex/api/app/rpc/pb/client/dataset"
	"github.com/allotroper/floqex/api/app/services/dataset"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type dashScopeProbe struct {
	datasetpb.UnimplementedDatasetServiceServer
	probes chan [2]string
	search chan *datasetpb.SearchSegmentsRequest
}

func (s *dashScopeProbe) ProbeTextRetrieval(_ context.Context, req *datasetpb.ProbeTextRetrievalRequest) (*datasetpb.ProbeTextRetrievalResponse, error) {
	if err := s.record(req.GetHost(), req.GetSecretKey(), req.GetModel(), req.GetModelType()); err != nil {
		return nil, err
	}
	return &datasetpb.ProbeTextRetrievalResponse{Ready: true}, nil
}

func (s *dashScopeProbe) ProbeImageEmbedding(_ context.Context, req *datasetpb.ProbeImageEmbeddingRequest) (*datasetpb.ProbeImageEmbeddingResponse, error) {
	p := req.GetProfile()
	if p.GetDimension() != 2560 {
		return nil, status.Error(codes.InvalidArgument, "invalid dimension")
	}
	if err := s.record(p.GetHost(), p.GetSecretKey(), p.GetModel(), "multimodal-embedding"); err != nil {
		return nil, err
	}
	return &datasetpb.ProbeImageEmbeddingResponse{Ready: true}, nil
}

func (s *dashScopeProbe) ProbeMultimodalRerank(_ context.Context, req *datasetpb.ProbeMultimodalRerankRequest) (*datasetpb.ProbeMultimodalRerankResponse, error) {
	p := req.GetProfile()
	if err := s.record(p.GetHost(), p.GetSecretKey(), p.GetModel(), "multimodal-reranker"); err != nil {
		return nil, err
	}
	return &datasetpb.ProbeMultimodalRerankResponse{Ready: true}, nil
}

func (s *dashScopeProbe) record(address, key, model, modelType string) error {
	if address != host || key != "fixture-key" {
		return status.Error(codes.PermissionDenied, "fixture-key")
	}
	s.probes <- [2]string{model, modelType}
	if model == "denied" {
		return status.Error(codes.PermissionDenied, "fixture-key")
	}
	return nil
}

func (s *dashScopeProbe) SearchSegments(_ context.Context, req *datasetpb.SearchSegmentsRequest) (*datasetpb.SearchSegmentsResponse, error) {
	s.search <- req
	return &datasetpb.SearchSegmentsResponse{Results: "[]"}, nil
}

func TestDashScopeProvider(t *testing.T) {
	router := setup(t)
	stub := &dashScopeProbe{probes: make(chan [2]string, 8)}
	setupRPC(t, stub)
	var supply core_provider.CoreProvider
	const models = `,"models":[{"model_name":"qwen-plus","model_type":"llm"},{"model_name":"text-embedding-v4","model_type":"text-embedding"},{"model_name":"qwen3-rerank","model_type":"reranker"},{"model_name":"qwen3-vl-embedding","model_type":"multimodal-embedding"},{"model_name":"qwen3-vl-rerank","model_type":"multimodal-reranker"}]`
	call(t, router, "POST", providers, payload("dashscope", host, "fixture-key", models), 201, &supply)
	if len(supply.Models) != 5 {
		t.Fatalf("got %d models, expected 5", len(supply.Models))
	}
	modelsPath := "/" + supply.ID + "/models/"
	for _, model := range supply.Models {
		if model.ModelType == "llm" {
			continue
		}
		var list []core_provider.CoreProvider
		call(t, router, "GET", providers+"?model_type="+model.ModelType, "", 200, &list)
		if len(list) != 1 || len(list[0].Models) != 1 || list[0].Models[0].ID != model.ID {
			t.Fatalf("filter did not return the saved %s model", model.ModelType)
		}
		call(t, router, "POST", providers+modelsPath+model.ID+"/test", "", 200, nil)
		if len(stub.probes) != 1 || <-stub.probes != [2]string{model.ModelName, model.ModelType} {
			t.Fatalf("connection test dispatched to the wrong %s adapter", model.ModelType)
		}
	}
	multi := supply.Models[4]
	testPath := modelsPath + multi.ID + "/test"
	call(t, router, "POST", otherProviders+testPath, "", 422, nil)
	if len(stub.probes) != 0 {
		t.Fatal("cross-workspace request reached the probe")
	}
	deniedModel := `{"model":{"model_name":"denied","model_type":"multimodal-reranker"}}`
	call(t, router, "PUT", providers+modelsPath+multi.ID, deniedModel, 200, nil)
	call(t, router, "POST", providers+testPath, "", 422, nil)
	if len(stub.probes) != 1 || (<-stub.probes)[0] != "denied" {
		t.Fatal("probe did not load the current model")
	}
	call(t, router, "POST", providers, payload("openai", host, "fixture-key", fmt.Sprintf(`,"models":[{"model_name":%q,"model_type":%q}]`, multi.ModelName, multi.ModelType)), 422, nil)
}

func TestDocumentRetrievalProviderRouting(t *testing.T) {
	router := setup(t)
	stub := &dashScopeProbe{search: make(chan *datasetpb.SearchSegmentsRequest, 4)}
	setupRPC(t, stub)
	var embeddingProvider, rankProvider core_provider.CoreProvider
	call(t, router, "POST", providers, payload("openai", host, "fixture-key", `,"models":[`+embedding+`]`), 201, &embeddingProvider)
	const rankHost = "https://dashscope.example.invalid"
	call(t, router, "POST", providers, payload("dashscope", rankHost, "fixture-key",
		`,"models":[{"model_name":"qwen3-rerank","model_type":"reranker"},{"model_name":"qwen3-vl-rerank","model_type":"multimodal-reranker"}]`), 201, &rankProvider)
	embeddingModel, rankModel := embeddingProvider.Models[0], rankProvider.Models[0]
	method := knowledge.RetrievalMethod{
		SearchMethod: "semantic_search", RerankEnable: true,
		RerankProviderId: &rankProvider.ID, RerankModelId: &rankModel.ID, RerankModel: &rankModel.ModelName,
		Weights: &knowledge.Weights{Vector: &knowledge.WeightVector{EmbeddingProviderId: embeddingProvider.ID, EmbeddingModelId: embeddingModel.ID}},
	}
	ds := core_dataset.CoreDataset{WorkspaceId: embeddingProvider.WorkspaceId, Provider: "openai", IndexingMethod: "expensive",
		Model: &embeddingModel.ModelName, RetrievalMethodStruct: &method}
	ds.ID = "100000000000035"
	if _, err := dataset.SearchSegments(t.Context(), ds, "测试查询", method); err != nil {
		t.Fatal(err)
	}
	if len(stub.search) != 1 {
		t.Fatal("retrieval was not dispatched")
	}
	var runtime store.Dataset
	if err := json.Unmarshal([]byte((<-stub.search).Dataset), &runtime); err != nil {
		t.Fatal(err)
	}
	if runtime.Provider != "openai" || runtime.ProviderHost != host || runtime.RerankProvider != "dashscope" ||
		runtime.RerankProviderHost != rankHost || runtime.RerankProviderSecret != "fixture-key" {
		t.Fatal("runtime did not route embedding and rerank separately")
	}
	method.RerankModelId = &rankProvider.Models[1].ID
	if _, err := dataset.SearchSegments(t.Context(), ds, "测试查询", method); err == nil || len(stub.search) != 0 {
		t.Fatal("multimodal rerank was used on the document rerank path")
	}
}
