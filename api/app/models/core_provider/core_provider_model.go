package core_provider

import (
	"encoding/json"
	"gorm.io/gorm"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	"github.com/allotroper/floqex/api/library/database"
)

type CoreProvider struct {
	models.BaseModel

	WorkspaceId      string                 `json:"workspace_id"`
	ProviderName     string                 `json:"provider_name"`
	Remark           string                 `json:"remark"`
	SecretConfig     json.RawMessage        `json:"-"`
	SecretConfigData map[string]interface{} `json:"secret_config" gorm:"-"`

	IsAvailable bool `json:"is_available"`

	Models []core_provider_model.CoreProviderModel `json:"models" gorm:"foreignKey:ProviderId;references:ID"`

	models.CommonTimestampsField
}

func (coreProvider *CoreProvider) Create() *gorm.DB {
	return database.DB.Create(&coreProvider)
}

func (coreProvider *CoreProvider) Save() *gorm.DB {
	return database.DB.Save(&coreProvider)
}

func (coreProvider *CoreProvider) Delete() *gorm.DB {
	return database.DB.Delete(&coreProvider)
}
