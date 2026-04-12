package core_dataset

import (
	"encoding/json"
	"gorm.io/gorm"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
)

// func (coreDataset *CoreDataset) BeforeSave(tx *gorm.DB) (err error) {}
// func (coreDataset *CoreDataset) BeforeCreate(tx *gorm.DB) (err error) {}
// func (coreDataset *CoreDataset) AfterCreate(tx *gorm.DB) (err error) {}
// func (coreDataset *CoreDataset) BeforeUpdate(tx *gorm.DB) (err error) {}
// func (coreDataset *CoreDataset) AfterUpdate(tx *gorm.DB) (err error) {}
// func (coreDataset *CoreDataset) AfterSave(tx *gorm.DB) (err error) {}
// func (coreDataset *CoreDataset) BeforeDelete(tx *gorm.DB) (err error) {}
// func (coreDataset *CoreDataset) AfterDelete(tx *gorm.DB) (err error) {}

func (coreDataset *CoreDataset) AfterFind(tx *gorm.DB) (err error) {
	if coreDataset.RetrievalMethod != nil {
		var retrievalMethod knowledge.RetrievalMethod
		err := json.Unmarshal(*coreDataset.RetrievalMethod, &retrievalMethod)
		if err != nil {
			return err
		}
		coreDataset.RetrievalMethodStruct = &retrievalMethod
	}
	
	return nil
}
