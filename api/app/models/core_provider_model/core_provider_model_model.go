package core_provider_model

import (
	"encoding/json"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"
	"gorm.io/gorm"
)

type CoreProviderModel struct {
	models.BaseModel

	ProviderId     string `json:"provider_id"`
	ModelName      string `json:"model_name"`
	ModelType      string `json:"model_type"`
	SupportsVision bool   `json:"supports_vision" gorm:"-"`

	Configs     json.RawMessage        `json:"-"`
	ConfigsData map[string]interface{} `json:"configs" gorm:"-"`

	IsAvailable bool `json:"is_available"`

	models.CommonTimestampsField
}

func (coreProviderModel *CoreProviderModel) Create() *gorm.DB {
	return database.DB.Create(&coreProviderModel)
}

func (coreProviderModel *CoreProviderModel) Save() *gorm.DB {
	return database.DB.Save(&coreProviderModel)
}

func (coreProviderModel *CoreProviderModel) Delete() *gorm.DB {
	return database.DB.Delete(&coreProviderModel)
}
