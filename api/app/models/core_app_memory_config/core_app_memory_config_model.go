package core_app_memory_config

import (
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"

	"gorm.io/gorm"
)

type CoreAppMemoryConfig struct {
	models.BaseModel

	WorkspaceId              string `json:"workspace_id"`
	AppId                    string `json:"app_id"`
	EmbeddingProviderId      string `json:"embedding_provider_id"`
	EmbeddingProviderModelId string `json:"embedding_provider_model_id"`
	EmbeddingModelName       string `json:"embedding_model_name"`

	models.CommonTimestampsField
}

func (CoreAppMemoryConfig) TableName() string {
	return "core_app_memory_configs"
}

func (m *CoreAppMemoryConfig) Create() *gorm.DB {
	return database.DB.Create(m)
}

func (m *CoreAppMemoryConfig) Save() *gorm.DB {
	return database.DB.Save(m)
}

func (m *CoreAppMemoryConfig) Delete() *gorm.DB {
	return database.DB.Delete(m)
}
