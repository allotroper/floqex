package core_provider_model

import (
	"encoding/json"

	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
	"gorm.io/gorm"
)

func (coreProviderModel *CoreProviderModel) BeforeSave(tx *gorm.DB) (err error) {
	err = coreProviderModel.BaseModel.BeforeSave(tx)
	if err != nil {
		return err
	}

	coreProviderModel.Configs, err = json.Marshal(coreProviderModel.ConfigsData)
	return
}

func (coreProviderModel *CoreProviderModel) BeforeCreate(tx *gorm.DB) (err error) {
	err = coreProviderModel.BaseModel.BeforeCreate(tx)
	if err != nil {
		return err
	}

	coreProviderModel.Configs, err = json.Marshal(coreProviderModel.ConfigsData)
	return
}

// func (coreProviderModel *CoreProviderModel) AfterCreate(tx *gorm.DB) (err error) {}
// func (coreProviderModel *CoreProviderModel) BeforeUpdate(tx *gorm.DB) (err error) {}
// func (coreProviderModel *CoreProviderModel) AfterUpdate(tx *gorm.DB) (err error) {}
// func (coreProviderModel *CoreProviderModel) AfterSave(tx *gorm.DB) (err error) {}
// func (coreProviderModel *CoreProviderModel) BeforeDelete(tx *gorm.DB) (err error) {}
// func (coreProviderModel *CoreProviderModel) AfterDelete(tx *gorm.DB) (err error) {}

func (coreProviderModel *CoreProviderModel) AfterFind(tx *gorm.DB) (err error) {
	coreProviderModel.ConfigsData = nil
	err = json.Unmarshal(coreProviderModel.Configs, &coreProviderModel.ConfigsData)
	coreProviderModel.SupportsVision = coreProviderModel.ModelType == constant.LLM && coreProviderModel.ConfigsData["supports_vision"] == true
	return
}
