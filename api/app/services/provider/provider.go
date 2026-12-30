package provider

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/allotroper/floqex/api/app/define"
	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/core_provider"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
)

func GetPlateFormat(section string) (map[string]map[string][]string, error) {
	if section != constant.CREDENTIAL && section != constant.MODEL {
		return nil, exceptions.ErrInvalidArgument
	}

	return model_provider.Plates(section), nil
}

func GetWorkspaceProviders(workspaceID, modelType string) ([]core_provider.CoreProvider, error) {
	var providers []core_provider.CoreProvider
	query := database.DB.Where("workspace_id = ?", workspaceID)
	if modelType == "" {
		query = query.Preload("Models")
	} else {
		query = query.Where("is_available = ?", true).
			Preload("Models", "model_type = ? AND is_available = ?", modelType, true)
	}
	if err := query.Find(&providers).Error; err != nil {
		return nil, ErrStorage
	}
	if modelType != "" {
		providers = slices.DeleteFunc(providers, func(p core_provider.CoreProvider) bool {
			return len(p.Models) == 0 || !model_provider.SupportsModelType(p.ProviderName, modelType)
		})
	}
	return providers, nil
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

	if !model_provider.SupportsModelType(cp.ProviderName, pm.ModelType) || (modelType != "" && pm.ModelType != modelType) {
		return "", "", exceptions.ErrInvalidArgument
	}

	return cp.ProviderName, pm.ModelName, nil
}

func ResolveWorkspaceProviderRuntime(workspaceId string, providerName string, modelName string, modelType string) (string, string, error) {
	providers, err := GetWorkspaceProviders(workspaceId, modelType)
	if err != nil {
		return "", "", err
	}

	for _, cp := range providers {
		if !cp.IsAvailable || cp.ProviderName != providerName {
			continue
		}

		for _, pm := range cp.Models {
			if !pm.IsAvailable || pm.ModelName != modelName {
				continue
			}
			if !model_provider.SupportsModelType(cp.ProviderName, pm.ModelType) || (modelType != "" && pm.ModelType != modelType) {
				continue
			}

			return runtimeCredential(cp)
		}
	}

	return "", "", exceptions.ErrProviderModelNotFound
}

func ResolveWorkspaceProviderRuntimeByID(workspaceId, providerId, modelType string) (string, string, error) {
	cp := core_provider.GetMulti(map[string]interface{}{
		"id":           providerId,
		"workspace_id": workspaceId,
	})
	if cp.ID == "" || !cp.IsAvailable {
		return "", "", exceptions.ErrProviderNotFound
	}
	if !model_provider.SupportsModelType(cp.ProviderName, modelType) {
		return "", "", exceptions.ErrInvalidArgument
	}
	return runtimeCredential(cp)
}

func runtimeCredential(cp core_provider.CoreProvider) (string, string, error) {
	cfg, err := model_provider.Register(cp.ProviderName, &cp.SecretConfig)
	if err != nil || cfg.Validate(constant.CREDENTIAL) != nil {
		return "", "", errors.New("模型供应凭证无效")
	}
	return cfg.Host, cfg.SecretKey, nil
}

// ErrStorage keeps database errors (which may contain credential values)
// separate from validation errors returned to clients.
var ErrStorage = errors.New("模型供应数据读写失败")

func credentials(name string, settings json.RawMessage, previous *core_provider.CoreProvider) (map[string]any, error) {
	cfg, err := model_provider.Register(name, &settings)
	if err != nil {
		return nil, err
	}
	if cfg.SecretKey == define.DisplayHidden && previous != nil {
		var saved base.Credential
		if err := json.Unmarshal(previous.SecretConfig, &saved); err != nil {
			return nil, ErrStorage
		}
		if previous.ProviderName != name || base.NormalizeHost(saved.Host) != base.NormalizeHost(cfg.Host) {
			return nil, errors.New("更改协议或基础地址后，请重新填写 API 密钥")
		}
		cfg.SecretKey = saved.SecretKey
	}
	if err := cfg.Validate(constant.CREDENTIAL); err != nil {
		return nil, err
	}
	return cfg.GetCredential(), nil
}

func parseModel(protocol string, data json.RawMessage, previous *core_provider_model.CoreProviderModel) (core_provider_model.CoreProviderModel, error) {
	cfg, err := model_provider.Register(protocol, &data)
	if err != nil {
		return core_provider_model.CoreProviderModel{}, err
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || fields["supports_vision"] != nil && cfg.SupportsVision == nil {
		return core_provider_model.CoreProviderModel{}, errors.New("图片输入设置必须为布尔值")
	}
	// encoding/json matches struct fields case-insensitively. Do not let a
	// differently cased alias override an explicit false in the same object.
	for name := range fields {
		if name != "supports_vision" && strings.EqualFold(name, "supports_vision") {
			return core_provider_model.CoreProviderModel{}, errors.New("图片输入字段须使用 supports_vision")
		}
	}
	if previous != nil {
		if cfg.SupportsVision != nil && fields["model_name"] == nil && fields["model_type"] == nil {
			cfg.Name, cfg.Type = previous.ModelName, previous.ModelType
		}
		if cfg.SupportsVision == nil && strings.TrimSpace(cfg.Type) == constant.LLM {
			cfg.SupportsVision = &previous.SupportsVision
		}
		if fields["dimension"] == nil && previous.ModelType == constant.MultimodalEmbedding && strings.TrimSpace(cfg.Type) == previous.ModelType {
			cfg.Dimension = embeddingDimension(previous.ConfigsData)
		}
	}
	if fields["dimension"] != nil && cfg.Dimension == 0 {
		return core_provider_model.CoreProviderModel{}, errors.New("向量维度必须为正整数")
	}
	if err := cfg.Validate(constant.MODEL); err != nil {
		return core_provider_model.CoreProviderModel{}, err
	}
	configs := cfg.GetModel()
	if previous != nil && previous.ModelType == cfg.Type {
		// Keep private defaults such as sampling limits when toggling vision.
		for name, value := range previous.ConfigsData {
			if _, present := configs[name]; !present {
				configs[name] = value
			}
		}
	}
	return core_provider_model.CoreProviderModel{
		ModelName:      cfg.Name,
		ModelType:      cfg.Type,
		ConfigsData:    configs,
		SupportsVision: configs["supports_vision"] == true,
		IsAvailable:    true,
	}, nil
}

func CreateProvider(workspaceID, name string, settings json.RawMessage, remark string, models ...json.RawMessage) (core_provider.CoreProvider, error) {
	config, err := credentials(name, settings, nil)
	if err != nil {
		return core_provider.CoreProvider{}, err
	}
	cp := core_provider.CoreProvider{
		WorkspaceId:      workspaceID,
		ProviderName:     name,
		Remark:           strings.TrimSpace(remark),
		SecretConfigData: config,
		IsAvailable:      true,
	}
	initial := make([]core_provider_model.CoreProviderModel, 0, len(models))
	seen := make(map[base.Model]bool)
	for _, data := range models {
		model, err := parseModel(name, data, nil)
		if err != nil {
			return core_provider.CoreProvider{}, err
		}
		key := base.Model{Name: model.ModelName, Type: model.ModelType}
		if seen[key] {
			return core_provider.CoreProvider{}, exceptions.ErrProviderModelAlreadyExists
		}
		seen[key] = true
		initial = append(initial, model)
	}
	err = database.DB.Transaction(func(tx *gorm.DB) error {
		if res := tx.Create(&cp); res.Error != nil || res.RowsAffected != 1 {
			return ErrStorage
		}
		if len(initial) == 0 {
			return nil
		}
		for i := range initial {
			initial[i].ProviderId = cp.ID
		}
		if res := tx.CreateInBatches(&initial, 100); res.Error != nil || res.RowsAffected != int64(len(initial)) {
			return ErrStorage
		}
		return nil
	})
	if err != nil {
		return core_provider.CoreProvider{}, ErrStorage
	}
	cp.Models = initial
	cp.SecretConfigData["secret_key"] = define.VisibleHidden
	return cp, nil
}

// All provider and child mutations lock the same parent row. A concurrent
// model insert must not pass validation against a stale protocol.
func withProvider(workspaceID, id string, change func(*gorm.DB, *core_provider.CoreProvider) error) error {
	var result error
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		var cp core_provider.CoreProvider
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("workspace_id = ? AND id = ?", workspaceID, id).Take(&cp).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				result = exceptions.ErrProviderNotFound
			}
			return err
		}
		result = change(tx, &cp)
		return result
	})
	if err != nil && result == nil {
		return ErrStorage
	}
	return result
}

func UpdateProvider(id, workspaceID, name string, settings json.RawMessage, remark string, isAvailable *bool) (core_provider.CoreProvider, error) {
	var updated core_provider.CoreProvider
	err := withProvider(workspaceID, id, func(tx *gorm.DB, cp *core_provider.CoreProvider) error {
		config, err := credentials(name, settings, cp)
		if err != nil {
			return err
		}
		if name != cp.ProviderName {
			var models []core_provider_model.CoreProviderModel
			if err := tx.Where("provider_id = ?", cp.ID).Find(&models).Error; err != nil {
				return ErrStorage
			}
			for _, model := range models {
				if err := model_provider.ValidateModel(name, base.Model{Name: model.ModelName, Type: model.ModelType}); err != nil {
					return errors.New("已有模型与新协议不兼容，请先调整模型或新建供应")
				}
			}
		}
		cp.ProviderName, cp.SecretConfigData, cp.Remark = name, config, strings.TrimSpace(remark)
		if isAvailable != nil {
			cp.IsAvailable = *isAvailable
		}
		res := tx.Select("ProviderName", "Remark", "SecretConfig", "IsAvailable", "UpdatedAt").Updates(cp)
		if res.Error != nil || res.RowsAffected != 1 {
			return ErrStorage
		}
		cp.SecretConfigData["secret_key"] = define.VisibleHidden
		updated = *cp
		return nil
	})
	if err != nil {
		return core_provider.CoreProvider{}, err
	}
	return updated, nil
}

func DeleteProvider(id, workspaceID string) error {
	return withProvider(workspaceID, id, func(tx *gorm.DB, cp *core_provider.CoreProvider) error {
		if err := tx.Where("provider_id = ?", cp.ID).Delete(&core_provider_model.CoreProviderModel{}).Error; err != nil {
			return ErrStorage
		}
		res := tx.Delete(cp)
		if res.Error != nil || res.RowsAffected != 1 {
			return ErrStorage
		}
		return nil
	})
}

func checkDuplicate(tx *gorm.DB, model core_provider_model.CoreProviderModel) error {
	q := tx.Model(&core_provider_model.CoreProviderModel{}).
		Where("provider_id = ? AND model_name = ? AND model_type = ?", model.ProviderId, model.ModelName, model.ModelType)
	if model.ID != "" {
		q = q.Where("id <> ?", model.ID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return ErrStorage
	}
	if count != 0 {
		return exceptions.ErrProviderModelAlreadyExists
	}
	return nil
}

func AddProviderModel(id, workspaceID string, data json.RawMessage) (core_provider_model.CoreProviderModel, error) {
	var created core_provider_model.CoreProviderModel
	err := withProvider(workspaceID, id, func(tx *gorm.DB, cp *core_provider.CoreProvider) error {
		model, err := parseModel(cp.ProviderName, data, nil)
		if err != nil {
			return err
		}
		model.ProviderId = cp.ID
		if err := checkDuplicate(tx, model); err != nil {
			return err
		}
		if res := tx.Create(&model); res.Error != nil || res.RowsAffected != 1 {
			return ErrStorage
		}
		created = model
		return nil
	})
	if err != nil {
		return core_provider_model.CoreProviderModel{}, err
	}
	return created, nil
}

func UpdateProviderModel(providerID, workspaceID, modelID string, data json.RawMessage, isAvailable *bool) (core_provider_model.CoreProviderModel, error) {
	var updated core_provider_model.CoreProviderModel
	err := withProvider(workspaceID, providerID, func(tx *gorm.DB, cp *core_provider.CoreProvider) error {
		var model core_provider_model.CoreProviderModel
		err := tx.Where("provider_id = ? AND id = ?", cp.ID, modelID).Take(&model).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return exceptions.ErrProviderModelNotFound
		}
		if err != nil {
			return ErrStorage
		}
		next, err := parseModel(cp.ProviderName, data, &model)
		if err != nil {
			return err
		}
		model.ModelName, model.ModelType, model.ConfigsData = next.ModelName, next.ModelType, next.ConfigsData
		model.SupportsVision = next.SupportsVision
		if isAvailable != nil {
			model.IsAvailable = *isAvailable
		}
		if err := checkDuplicate(tx, model); err != nil {
			return err
		}
		res := tx.Select("ModelName", "ModelType", "Configs", "IsAvailable", "UpdatedAt").Updates(&model)
		if res.Error != nil || res.RowsAffected != 1 {
			return ErrStorage
		}
		updated = model
		return nil
	})
	if err != nil {
		return core_provider_model.CoreProviderModel{}, err
	}
	return updated, nil
}

func RemoveProviderModel(providerID, workspaceID, modelID string) error {
	return withProvider(workspaceID, providerID, func(tx *gorm.DB, cp *core_provider.CoreProvider) error {
		res := tx.Where("provider_id = ? AND id = ?", cp.ID, modelID).Delete(&core_provider_model.CoreProviderModel{})
		if res.Error != nil {
			return ErrStorage
		}
		if res.RowsAffected != 1 {
			return exceptions.ErrProviderModelNotFound
		}
		return nil
	})
}
