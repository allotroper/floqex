package app

import (
	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/core_app_memory_config"
	providerSvc "github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
)

func UpsertAppMemoryEmbeddingConfig(
	workspaceId, appId, embeddingProviderId, embeddingProviderModelId string,
) (core_app_memory_config.CoreAppMemoryConfig, error) {
	appRow, err := GetApp(workspaceId, appId)
	if err != nil {
		return core_app_memory_config.CoreAppMemoryConfig{}, err
	}
	if appRow.ID == "" {
		return core_app_memory_config.CoreAppMemoryConfig{}, exceptions.ErrAppNotFound
	}

	_, modelName, err := providerSvc.ResolveWorkspaceProviderModel(
		workspaceId, embeddingProviderId, embeddingProviderModelId, constant.TextEmbedding,
	)
	if err != nil {
		return core_app_memory_config.CoreAppMemoryConfig{}, err
	}

	cfg := core_app_memory_config.GetByAppId(appId)
	cfg.WorkspaceId = workspaceId
	cfg.AppId = appId
	cfg.EmbeddingProviderId = embeddingProviderId
	cfg.EmbeddingProviderModelId = embeddingProviderModelId
	cfg.EmbeddingModelName = modelName

	var saveErr error
	if cfg.ID == "" {
		saveErr = cfg.Create().Error
	} else {
		saveErr = cfg.Save().Error
	}
	if saveErr != nil {
		return core_app_memory_config.CoreAppMemoryConfig{}, saveErr
	}
	return cfg, nil
}

// GetAppMemoryConfig 读取应用用户记忆配置；未配置时返回零值结构（id 为空）。
func GetAppMemoryConfig(workspaceId, appId string) (core_app_memory_config.CoreAppMemoryConfig, error) {
	appRow, err := GetApp(workspaceId, appId)
	if err != nil {
		return core_app_memory_config.CoreAppMemoryConfig{}, err
	}
	if appRow.ID == "" {
		return core_app_memory_config.CoreAppMemoryConfig{}, exceptions.ErrAppNotFound
	}
	return core_app_memory_config.GetByAppId(appId), nil
}
