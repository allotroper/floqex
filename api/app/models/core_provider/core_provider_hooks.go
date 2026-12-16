package core_provider

import (
	"encoding/json"
	"errors"

	"github.com/allotroper/floqex/api/app/define"
	"gorm.io/gorm"
)

func (cp *CoreProvider) BeforeSave(tx *gorm.DB) error {
	if err := cp.BaseModel.BeforeSave(tx); err != nil {
		return err
	}
	// Only the service can authorize reusing a key for an unchanged destination.
	key, _ := cp.SecretConfigData["secret_key"].(string)
	if key == "" || key == define.DisplayHidden || key == define.VisibleHidden {
		return errors.New("模型供应凭证无效")
	}
	var err error
	cp.SecretConfig, err = json.Marshal(cp.SecretConfigData)
	return err
}

func (cp *CoreProvider) AfterFind(tx *gorm.DB) error {
	var public struct {
		Host string `json:"host"`
	}
	if err := json.Unmarshal(cp.SecretConfig, &public); err != nil {
		return err
	}
	cp.SecretConfigData = map[string]any{"host": public.Host, "secret_key": define.VisibleHidden}
	return nil
}
