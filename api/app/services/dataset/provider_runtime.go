package dataset

import (
	"context"
	"errors"

	providerSvc "github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
	"github.com/allotroper/floqex/api/library/deepcore/store"
)

func attachEmbeddingProviderRuntime(workspaceId string, ds *store.Dataset, retrievalMethod knowledge.RetrievalMethod) {
	if ds == nil {
		return
	}
	providerId := ""
	if retrievalMethod.Weights != nil && retrievalMethod.Weights.Vector != nil {
		providerId = retrievalMethod.Weights.Vector.EmbeddingProviderId
	}

	var (
		host   string
		secret string
		err    error
	)
	if providerId != "" {
		host, secret, err = providerSvc.ResolveWorkspaceProviderRuntimeByID(workspaceId, providerId, constant.TextEmbedding)
	} else {
		if ds.Provider == "" || ds.Model == "" {
			return
		}
		host, secret, err = providerSvc.ResolveWorkspaceProviderRuntime(
			workspaceId,
			ds.Provider,
			ds.Model,
			constant.TextEmbedding,
		)
	}
	if err != nil {
		return
	}
	ds.ProviderHost = host
	ds.ProviderSecret = secret
}

func attachRerankProviderRuntime(ctx context.Context, workspaceID string, ds *store.Dataset, rm *knowledge.RetrievalMethod) error {
	if !rm.RerankEnable {
		return nil
	}
	providerID, modelID := optionalString(rm.RerankProviderId), optionalString(rm.RerankModelId)
	// Older OpenAI-compatible configurations could omit model references
	// and use the existing embedding gateway's rerank endpoint.
	if providerID == "" && modelID == "" && ds.Provider != constant.DASHSCOPE {
		return nil
	}
	if modelID == "" {
		modelID = optionalString(rm.RerankModel)
		if modelID == "" {
			modelID = optionalString(rm.RerankModelOverride)
		}
	}
	if providerID == "" || optionalString(rm.RerankModelId) == "" {
		var err error
		providerID, modelID, _, err = resolveProviderModelByIDOrName(workspaceID, providerID, modelID, constant.Reranker)
		if err != nil {
			return errors.New("此知识库的文本重排序模型不可用")
		}
	}
	model, err := providerSvc.ResolveModelRuntime(ctx, workspaceID, providerID, modelID, constant.Reranker)
	if err != nil {
		return errors.New("此知识库的文本重排序模型不可用")
	}
	ds.RerankProvider, ds.RerankProviderHost, ds.RerankProviderSecret = model.Protocol, model.Host, model.SecretKey
	rm.RerankModel, rm.RerankModelOverride = &model.Model, &model.Model
	return nil
}
