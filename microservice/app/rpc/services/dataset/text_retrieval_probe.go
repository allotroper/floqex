package dataset

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/allotroper/floqex/microservice/app/rpc/pb/server/dataset"
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider"
	"github.com/allotroper/floqex/microservice/library/deepcore/rerank"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (p *Service) ProbeTextRetrieval(ctx context.Context, req *dataset.ProbeTextRetrievalRequest) (*dataset.ProbeTextRetrievalResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	model := strings.TrimSpace(req.GetModel())
	if model == "" || strings.TrimSpace(req.GetSecretKey()) == "" || strings.TrimSpace(req.GetHost()) == "" {
		return nil, status.Error(codes.InvalidArgument, "provider, model and credentials are required")
	}
	cfg := model_provider.RuntimeConfig{Host: req.GetHost(), SecretKey: req.GetSecretKey()}
	var err error
	switch req.GetModelType() {
	case "text-embedding":
		err = model_provider.ProbeDashScopeTextEmbedding(ctx, cfg, model)
	case "reranker":
		var client *rerank.Client
		client, err = rerank.NewDashScopeClient(cfg.Host, cfg.SecretKey)
		if err == nil {
			var ranked []document.Document
			ranked, err = client.RerankDocumentsContext(ctx, "blue sky", []document.Document{
				{PageContent: "A clear blue sky."}, {PageContent: "A book about flowers."},
			}, model, 1)
			if err == nil && len(ranked) != 1 {
				err = errors.New("reranker returned no result")
			}
		}
	default:
		return nil, status.Error(codes.InvalidArgument, "unsupported text retrieval model type")
	}
	if ctx.Err() != nil {
		return nil, status.FromContextError(ctx.Err()).Err()
	}
	if err != nil {
		return nil, status.Error(codes.Unavailable, "DashScope text retrieval probe failed")
	}
	return &dataset.ProbeTextRetrievalResponse{Ready: true}, nil
}
