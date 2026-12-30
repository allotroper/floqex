package provider

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
	"gorm.io/gorm"
)

// ModelRuntime is server-only. Never expose it directly in an API response or log.
type ModelRuntime struct {
	Protocol, Model, Type, Host, SecretKey string
	Dimension                              int
}

// ResolveModelRuntime reads the enabled model and its provider atomically.
func ResolveModelRuntime(ctx context.Context, workspaceID, providerID, modelID, modelType string) (ModelRuntime, error) {
	if database.DB == nil {
		return ModelRuntime{}, ErrStorage
	}
	if workspaceID == "" || providerID == "" || modelID == "" {
		return ModelRuntime{}, exceptions.ErrInvalidArgument
	}
	var row struct {
		ProviderName string
		SecretConfig json.RawMessage
		ModelName    string
		ModelType    string
		Configs      json.RawMessage
	}
	query := database.DB.WithContext(ctx).Table("core_providers AS p").
		Joins("JOIN core_provider_models AS m ON m.provider_id = p.id").
		Select("p.provider_name, p.secret_config, m.model_name, m.model_type, m.configs").
		Where("p.workspace_id = ? AND p.id = ? AND m.id = ? AND p.is_available AND m.is_available",
			workspaceID, providerID, modelID)
	if modelType != "" {
		query = query.Where("m.model_type = ?", modelType)
	}
	err := query.Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ModelRuntime{}, exceptions.ErrProviderModelNotFound
	}
	if err != nil {
		if ctx.Err() != nil {
			return ModelRuntime{}, ctx.Err()
		}
		return ModelRuntime{}, ErrStorage
	}
	p, err := model_provider.Register(row.ProviderName, &row.SecretConfig)
	if err != nil || p.Validate(constant.CREDENTIAL) != nil {
		return ModelRuntime{}, errors.New("模型供应凭证无效")
	}
	p.Model = base.Model{Name: row.ModelName, Type: row.ModelType}
	if row.ModelType == constant.MultimodalEmbedding {
		var configs map[string]any
		if json.Unmarshal(row.Configs, &configs) != nil || embeddingDimension(configs) == 0 {
			return ModelRuntime{}, errors.New("多模态嵌入配置无效，请核对模型维度")
		}
		p.Dimension = embeddingDimension(configs)
	}
	if err := p.Validate(constant.MODEL); err != nil {
		return ModelRuntime{}, err
	}
	return ModelRuntime{Protocol: row.ProviderName, Model: p.Name, Type: p.Type, Host: p.Host, SecretKey: p.SecretKey, Dimension: p.Dimension}, nil
}
