package dataset

import (
	"encoding/json"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/core_provider"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	providerSvc "github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
)

func NormalizeRetrievalMethodRaw(workspaceId string, raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 {
		return raw, nil
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	if err := normalizeRetrievalMethodPayload(workspaceId, payload); err != nil {
		return nil, err
	}
	buf, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return buf, nil
}

func NormalizeRetrievalMethodStruct(workspaceId string, rm *knowledge.RetrievalMethod) (*knowledge.RetrievalMethod, error) {
	if rm == nil {
		return nil, nil
	}
	raw, err := json.Marshal(rm)
	if err != nil {
		return nil, err
	}
	raw, err = NormalizeRetrievalMethodRaw(workspaceId, raw)
	if err != nil {
		return nil, err
	}
	var normalized knowledge.RetrievalMethod
	if err = json.Unmarshal(raw, &normalized); err != nil {
		return nil, err
	}
	return &normalized, nil
}

func normalizeRetrievalMethodPayload(workspaceId string, payload map[string]interface{}) error {
	rerankEnable, _ := payload["rerank_enable"].(bool)
	if rerankEnable {
		rerankProviderId, _ := payload["rerank_provider_id"].(string)
		rerankProviderModelId, _ := payload["rerank_provider_model_id"].(string)
		if rerankProviderModelId == "" {
			rerankProviderModelId, _ = payload["rerank_model_id"].(string)
		}
		if rerankProviderModelId == "" {
			rerankProviderModelId, _ = payload["rerank_model"].(string)
		}
		providerId, providerModelId, modelName, err := resolveProviderModelByIDOrName(
			workspaceId,
			rerankProviderId,
			rerankProviderModelId,
			constant.Reranker,
		)
		if err != nil {
			return err
		}
		payload["rerank_model"] = modelName
		payload["rerank_model_id"] = providerModelId
		payload["rerank_model_override"] = modelName
		payload["rerank_provider_id"] = providerId
		payload["rerank_provider_model_id"] = providerModelId
	} else {
		payload["rerank_model"] = nil
		payload["rerank_model_id"] = nil
		payload["rerank_model_override"] = nil
		payload["rerank_provider_id"] = nil
		payload["rerank_provider_model_id"] = nil
	}

	if weightsRaw, ok := payload["weights"].(map[string]interface{}); ok {
		if vectorRaw, ok := weightsRaw["weight_vector"].(map[string]interface{}); ok {
			vectorProviderId, _ := vectorRaw["embedding_provider_id"].(string)
			vectorProviderModelId, _ := vectorRaw["embedding_provider_model_id"].(string)
			if vectorProviderModelId == "" {
				vectorProviderModelId, _ = vectorRaw["embedding_model_id"].(string)
			}
			if vectorProviderModelId == "" {
				vectorProviderModelId, _ = vectorRaw["embedding_model"].(string)
			}
			if vectorProviderModelId != "" || vectorProviderId != "" {
				providerId, providerModelId, modelName, err := resolveProviderModelByIDOrName(
					workspaceId,
					vectorProviderId,
					vectorProviderModelId,
					constant.TextEmbedding,
				)
				if err != nil {
					return err
				}
				vectorRaw["embedding_model_override"] = modelName
				vectorRaw["embedding_model_id"] = providerModelId
				vectorRaw["embedding_provider_id"] = providerId
				vectorRaw["embedding_provider_model_id"] = providerModelId
				vectorRaw["embedding_model"] = modelName
			}
		}
	}
	return nil
}

func resolveProviderModelByIDOrName(workspaceId, providerId, modelIDOrName, modelType string) (string, string, string, error) {
	if modelIDOrName == "" {
		return "", "", "", exceptions.ErrInvalidArgument
	}
	if resolvedProviderId, modelId, modelName, ok := resolveProviderModelByID(workspaceId, providerId, modelIDOrName, modelType); ok {
		return resolvedProviderId, modelId, modelName, nil
	}
	return resolveProviderModelByName(workspaceId, providerId, modelIDOrName, modelType)
}

func resolveProviderModelByID(workspaceId, providerId, providerModelId, modelType string) (string, string, string, bool) {
	pm := core_provider_model.Get(providerModelId)
	if pm.ID == "" || !pm.IsAvailable || pm.ModelType != modelType {
		return "", "", "", false
	}
	if providerId != "" && pm.ProviderId != providerId {
		return "", "", "", false
	}
	cp := core_provider.GetMulti(map[string]interface{}{
		"id":           pm.ProviderId,
		"workspace_id": workspaceId,
	})
	if cp.ID == "" || !cp.IsAvailable || !model_provider.SupportsModelType(cp.ProviderName, modelType) {
		return "", "", "", false
	}
	return cp.ID, pm.ID, pm.ModelName, true
}

func resolveProviderModelByName(workspaceId, providerId, modelName, modelType string) (string, string, string, error) {
	providers, err := providerSvc.GetWorkspaceProviders(workspaceId, modelType)
	if err != nil {
		return "", "", "", err
	}
	var matchedProviderId, matchedProviderModelId string
	for _, cp := range providers {
		if providerId != "" && cp.ID != providerId {
			continue
		}
		for _, pm := range cp.Models {
			if !pm.IsAvailable || pm.ModelType != modelType || pm.ModelName != modelName {
				continue
			}
			if matchedProviderModelId != "" {
				return "", "", "", exceptions.ErrInvalidArgument
			}
			matchedProviderId = cp.ID
			matchedProviderModelId = pm.ID
		}
	}
	if matchedProviderId == "" || matchedProviderModelId == "" {
		return "", "", "", exceptions.ErrInvalidArgument
	}
	return matchedProviderId, matchedProviderModelId, modelName, nil
}
