package core_dataset_collection

import (
	"gorm.io/gorm"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"
)

type CoreDatasetCollection struct {
	models.BaseModel

	Model    string `json:"model"`
	Provider string `json:"provider"`

	Type string `json:"type"`

	Name string `json:"name"`

	models.CommonTimestampsField
}

func (coreDatasetCollection *CoreDatasetCollection) Create() *gorm.DB {
	return database.DB.Create(&coreDatasetCollection)
}

func (coreDatasetCollection *CoreDatasetCollection) Save() *gorm.DB {
	return database.DB.Save(&coreDatasetCollection)
}

func (coreDatasetCollection *CoreDatasetCollection) Delete() *gorm.DB {
	return database.DB.Delete(&coreDatasetCollection)
}
