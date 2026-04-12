package core_dataset_process_rule

import (
	"encoding/json"
	"gorm.io/gorm"
)

func (coreDatasetProcessRule *CoreDatasetProcessRule) BeforeSave(tx *gorm.DB) (err error) {
	err = coreDatasetProcessRule.BaseModel.BeforeSave(tx)
	if err != nil {
		return err
	}

	rules, err := json.Marshal(coreDatasetProcessRule.ProcessRule)
	if err != nil {
		return err
	}
	coreDatasetProcessRule.Rules = (*json.RawMessage)(&rules)
	return nil
}

func (coreDatasetProcessRule *CoreDatasetProcessRule) BeforeCreate(tx *gorm.DB) (err error) {
	err = coreDatasetProcessRule.BaseModel.BeforeCreate(tx)
	if err != nil {
		return err
	}

	rules, err := json.Marshal(coreDatasetProcessRule.ProcessRule)
	if err != nil {
		return err
	}
	coreDatasetProcessRule.Rules = (*json.RawMessage)(&rules)
	return nil
}

// func (coreDatasetProcessRule *CoreDatasetProcessRule) AfterCreate(tx *gorm.DB) (err error) {}
// func (coreDatasetProcessRule *CoreDatasetProcessRule) BeforeUpdate(tx *gorm.DB) (err error) {}
// func (coreDatasetProcessRule *CoreDatasetProcessRule) AfterUpdate(tx *gorm.DB) (err error) {}
// func (coreDatasetProcessRule *CoreDatasetProcessRule) AfterSave(tx *gorm.DB) (err error) {}
// func (coreDatasetProcessRule *CoreDatasetProcessRule) BeforeDelete(tx *gorm.DB) (err error) {}
// func (coreDatasetProcessRule *CoreDatasetProcessRule) AfterDelete(tx *gorm.DB) (err error) {}

func (coreDatasetProcessRule *CoreDatasetProcessRule) AfterFind(tx *gorm.DB) (err error) {
	if coreDatasetProcessRule.Rules != nil {
		err = json.Unmarshal(*coreDatasetProcessRule.Rules, &coreDatasetProcessRule.ProcessRule)
		if err != nil {
			return err
		}
	}
	return nil
}
