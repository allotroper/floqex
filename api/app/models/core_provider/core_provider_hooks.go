package core_provider

import (
	"encoding/json"
	"gorm.io/gorm"
	"github.com/allotroper/floqex/api/app/define"
)

func (coreProvider *CoreProvider) BeforeSave(tx *gorm.DB) (err error) {
	err = coreProvider.BaseModel.BeforeSave(tx)
	if err != nil {
		return err
	}

	if coreProvider.SecretConfigData["secret_key"] == define.DisplayHidden {
		var origSecretConfigData map[string]interface{}
		err := json.Unmarshal(coreProvider.SecretConfig, &origSecretConfigData)
		if err != nil {
			return err
		}
		coreProvider.SecretConfigData["secret_key"] = origSecretConfigData["secret_key"]
	}

	coreProvider.SecretConfig, err = json.Marshal(coreProvider.SecretConfigData)
	return
}

func (coreProvider *CoreProvider) BeforeCreate(tx *gorm.DB) (err error) {
	err = coreProvider.BaseModel.BeforeCreate(tx)
	if err != nil {
		return err
	}

	coreProvider.SecretConfig, err = json.Marshal(coreProvider.SecretConfigData)
	return
}

// func (coreProvider *CoreProvider) AfterCreate(tx *gorm.DB) (err error) {}
// func (coreProvider *CoreProvider) BeforeUpdate(tx *gorm.DB) (err error) {}
// func (coreProvider *CoreProvider) AfterUpdate(tx *gorm.DB) (err error) {}
// func (coreProvider *CoreProvider) AfterSave(tx *gorm.DB) (err error) {}
// func (coreProvider *CoreProvider) BeforeDelete(tx *gorm.DB) (err error) {}
// func (coreProvider *CoreProvider) AfterDelete(tx *gorm.DB) (err error) {}

func (coreProvider *CoreProvider) AfterFind(tx *gorm.DB) (err error) {
	err = json.Unmarshal(coreProvider.SecretConfig, &coreProvider.SecretConfigData)
	coreProvider.SecretConfigData["secret_key"] = define.VisibleHidden
	return
}
