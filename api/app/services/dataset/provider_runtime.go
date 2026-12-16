package dataset

import (
	providerSvc "github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
	"github.com/allotroper/floqex/api/library/deepcore/store"
)

func attachEmbeddingProviderRuntime(workspaceId string, ds *store.Dataset, retrievalMethod knowledge.RetrievalMethod) {
	if ds == nil {
		return
	}
	providerId := providerIDForRuntime(retrievalMethod)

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

func providerIDForRuntime(rm knowledge.RetrievalMethod) string {
	embeddingProviderID := ""
	if rm.Weights != nil && rm.Weights.Vector != nil {
		embeddingProviderID = rm.Weights.Vector.EmbeddingProviderId
	}
	rerankProviderID := ""
	if rm.RerankProviderId != nil {
		rerankProviderID = *rm.RerankProviderId
	}
	if rm.SearchMethod == "keywords_search" {
		if rm.RerankEnable && rerankProviderID != "" {
			return rerankProviderID
		}
		return embeddingProviderID
	}
	if embeddingProviderID != "" {
		return embeddingProviderID
	}
	if rm.RerankEnable && rerankProviderID != "" {
		return rerankProviderID
	}
	return ""
}
