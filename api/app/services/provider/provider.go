package provider

import (
	"encoding/json"
	"github.com/allotroper/floqex/api/app/define"
	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/core_provider"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
	"github.com/allotroper/floqex/api/library/logger"
	"gorm.io/gorm"
)

func GetPlateFormat(base string) (map[string]map[string][]string, error) {
	if base == "" ||
		(base != "credential" && base != "model") {
		return nil, exceptions.ErrInvalidArgument
	}

	return model_provider.Plates(base), nil
}

func CreateProvider(workspaceId string, name string, settings json.RawMessage, remark string) (core_provider.CoreProvider, error) {
	provider, err := model_provider.Register(name, &settings)
	if err != nil {
		return core_provider.CoreProvider{}, err
	}

	err = provider.Validate(constant.CREDENTIAL)
	if err != nil {
		return core_provider.CoreProvider{}, err
	}

	cp := core_provider.CoreProvider{
		WorkspaceId:      workspaceId,
		ProviderName:     name,
		Remark:           remark,
		SecretConfigData: provider.GetCredential(),
		IsAvailable:      true,
	}
	if err := cp.Create().Error; err != nil {
		logger.ErrorString("Provider", "CreateProvider", err.Error())
		return core_provider.CoreProvider{}, err
	}

	cp.SecretConfigData["secret_key"] = define.VisibleHidden

	return cp, nil
}

func GetWorkspaceProviders(workspaceId string, modelType string) []core_provider.CoreProvider {
	provider := core_provider.AllMultiWithModels(map[string]interface{}{
		"workspace_id": workspaceId,
	})

	if modelType == "" {
		return provider
	}

	filtered := make([]core_provider.CoreProvider, 0, len(provider))
	for _, p := range provider {
		if len(p.Models) == 0 {
			continue
		}
		models := make([]core_provider_model.CoreProviderModel, 0, len(p.Models))
		for _, m := range p.Models {
			if m.ModelType == modelType {
				models = append(models, m)
			}
		}
		if len(models) == 0 {
			continue
		}
		p.Models = models
		filtered = append(filtered, p)
	}
	return filtered
}

func ResolveWorkspaceProviderModel(workspaceId string, providerId string, providerModelId string, modelType string) (string, string, error) {
	cp := core_provider.GetMulti(map[string]interface{}{
		"id":           providerId,
		"workspace_id": workspaceId,
	})
	if cp.ID == "" || !cp.IsAvailable {
		return "", "", exceptions.ErrProviderNotFound
	}

	pm := core_provider_model.GetMulti(map[string]interface{}{
		"id":          providerModelId,
		"provider_id": providerId,
	})
	if pm.ID == "" || !pm.IsAvailable {
		return "", "", exceptions.ErrProviderModelNotFound
	}

	if modelType != "" && pm.ModelType != modelType {
		return "", "", exceptions.ErrInvalidArgument
	}

	return cp.ProviderName, pm.ModelName, nil
}

func ResolveWorkspaceProviderRuntime(workspaceId string, providerName string, modelName string, modelType string) (string, string, error) {
	providers := core_provider.AllMultiWithModels(map[string]interface{}{
		"workspace_id": workspaceId,
	})

	for _, cp := range providers {
		if !cp.IsAvailable || cp.ProviderName != providerName {
			continue
		}

		for _, pm := range cp.Models {
			if !pm.IsAvailable || pm.ModelName != modelName {
				continue
			}
			if modelType != "" && pm.ModelType != modelType {
				continue
			}

			secret := ""
			host := ""
			var credential map[string]interface{}
			_ = json.Unmarshal(cp.SecretConfig, &credential)
			if v, ok := credential["secret_key"].(string); ok {
				secret = v
			}
			if v, ok := credential["host"].(string); ok {
				host = v
			}
			return host, secret, nil
		}
	}

	return "", "", exceptions.ErrProviderModelNotFound
}

func ResolveWorkspaceProviderRuntimeByID(workspaceId string, providerId string) (string, string, error) {
	cp := core_provider.GetMulti(map[string]interface{}{
		"id":           providerId,
		"workspace_id": workspaceId,
	})
	if cp.ID == "" || !cp.IsAvailable {
		return "", "", exceptions.ErrProviderNotFound
	}
	secret := ""
	host := ""
	var credential map[string]interface{}
	_ = json.Unmarshal(cp.SecretConfig, &credential)
	if v, ok := credential["secret_key"].(string); ok {
		secret = v
	}
	if v, ok := credential["host"].(string); ok {
		host = v
	}
	return host, secret, nil
}

func UpdateProvider(id string, workspaceId string, name string, settings json.RawMessage, remark string, isAvailable bool) (core_provider.CoreProvider, error) {
	cp := core_provider.GetMulti(map[string]interface{}{
		"id":           id,
		"workspace_id": workspaceId,
	})
	if cp.ID == "" {
		return core_provider.CoreProvider{}, exceptions.ErrProviderNotFound
	}

	provider, err := model_provider.Register(name, &settings)
	if err != nil {
		return core_provider.CoreProvider{}, err
	}

	err = provider.Validate(constant.CREDENTIAL)
	if err != nil {
		return core_provider.CoreProvider{}, err
	}

	cp.ProviderName = name
	cp.Remark = remark
	cp.SecretConfigData = provider.GetCredential()
	cp.IsAvailable = isAvailable

	if err := cp.Save().Error; err != nil {
		logger.ErrorString("Provider", "UpdateProvider", err.Error())
		return core_provider.CoreProvider{}, err
	}

	cp.SecretConfigData["secret_key"] = define.VisibleHidden
	return cp, nil
}

func DeleteProvider(id string, workspaceId string) error {
	cp := core_provider.GetMulti(map[string]interface{}{
		"id":           id,
		"workspace_id": workspaceId,
	})

	if cp.ID == "" {
		return exceptions.ErrProviderNotFound
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&cp).Error; err != nil {
			return err
		}

		if err := tx.Where("provider_id = ?", cp.ID).Delete(&core_provider_model.CoreProviderModel{}).Error; err != nil {
			return err
		}

		return nil
	})
	return err
}

func AddProviderModel(id string, workspaceId string, data json.RawMessage) (core_provider_model.CoreProviderModel, error) {
	cp := core_provider.GetMulti(map[string]interface{}{
		"id":           id,
		"workspace_id": workspaceId,
	})

	if cp.ID == "" {
		return core_provider_model.CoreProviderModel{}, exceptions.ErrProviderNotFound
	}

	provider, err := model_provider.Register(cp.ProviderName, &data)
	if err != nil {
		return core_provider_model.CoreProviderModel{}, err
	}

	err = provider.Validate(constant.MODEL)
	if err != nil {
		return core_provider_model.CoreProviderModel{}, err
	}

	if core_provider_model.GetMulti(map[string]interface{}{
		"provider_id": cp.ID,
		"model_name":  provider.GetModel()["model_name"].(string),
		"model_type":  provider.GetModel()["model_type"].(string),
	}).ID != "" {
		return core_provider_model.CoreProviderModel{}, exceptions.ErrProviderModelAlreadyExists
	}

	model := core_provider_model.CoreProviderModel{
		ProviderId:  cp.ID,
		ModelName:   provider.GetModel()["model_name"].(string),
		ModelType:   provider.GetModel()["model_type"].(string),
		ConfigsData: provider.GetModel(),
		IsAvailable: true,
	}

	if err = model.Create().Error; err != nil {
		logger.ErrorString("Provider", "AddProviderModel", err.Error())
		return core_provider_model.CoreProviderModel{}, err
	}

	return model, nil
}

func UpdateProviderModel(providerId string, workspaceId string, modelId string, data json.RawMessage, isAvailable bool) (core_provider_model.CoreProviderModel, error) {
	cp := core_provider.GetMulti(map[string]interface{}{
		"id":           providerId,
		"workspace_id": workspaceId,
	})

	if cp.ID == "" {
		return core_provider_model.CoreProviderModel{}, exceptions.ErrProviderNotFound
	}

	provider, err := model_provider.Register(cp.ProviderName, &data)
	if err != nil {
		return core_provider_model.CoreProviderModel{}, err
	}

	err = provider.Validate(constant.MODEL)
	if err != nil {
		return core_provider_model.CoreProviderModel{}, err
	}

	model := core_provider_model.GetMulti(map[string]interface{}{
		"provider_id": providerId,
		"id":          modelId,
	})

	if model.ID == "" {
		return core_provider_model.CoreProviderModel{}, exceptions.ErrProviderModelNotFound
	}

	if model.ModelName != provider.GetModel()["model_name"].(string) || model.ModelType != provider.GetModel()["model_type"].(string) {
		pm := core_provider_model.GetMulti(map[string]interface{}{
			"provider_id": providerId,
			"model_name":  provider.GetModel()["model_name"].(string),
			"model_type":  provider.GetModel()["model_type"].(string),
		})

		if pm.ID != "" {
			return core_provider_model.CoreProviderModel{}, exceptions.ErrProviderModelAlreadyExists
		}

		model.ModelName = provider.GetModel()["model_name"].(string)
		model.ModelType = provider.GetModel()["model_type"].(string)
	}

	model.IsAvailable = isAvailable
	model.ConfigsData = provider.GetModel()
	if err = model.Save().Error; err != nil {
		logger.ErrorString("Provider", "UpdateProviderModel", err.Error())
		return core_provider_model.CoreProviderModel{}, err
	}

	return model, nil
}

func RemoveProviderModel(providerId string, workspaceId string, modelId string) error {
	cp := core_provider.GetMulti(map[string]interface{}{
		"id":           providerId,
		"workspace_id": workspaceId,
	})

	if cp.ID == "" {
		return exceptions.ErrProviderNotFound
	}

	model := core_provider_model.GetMulti(map[string]interface{}{
		"provider_id": providerId,
		"id":          modelId,
	})

	if model.ID == "" {
		return exceptions.ErrProviderModelNotFound
	}

	return model.Delete().Error
}
