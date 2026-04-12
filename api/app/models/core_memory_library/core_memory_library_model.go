package core_memory_library

import (
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"

	"gorm.io/gorm"
)

type CoreMemoryLibrary struct {
	models.BaseModel

	WorkspaceId    string `json:"workspace_id"`
	AppId          string `json:"app_id"`
	Scope          string `json:"scope"`
	SourceType     string `json:"source_type"`
	SourceId       string `json:"source_id"`
	CollectionName string `json:"collection_name"`

	Enable bool `json:"enable"`

	models.CommonTimestampsField
}

func (CoreMemoryLibrary) TableName() string {
	return "core_memory_libraries"
}

func (coreMemoryLibrary *CoreMemoryLibrary) Create() *gorm.DB {
	return database.DB.Create(&coreMemoryLibrary)
}

func (coreMemoryLibrary *CoreMemoryLibrary) Save() *gorm.DB {
	return database.DB.Save(&coreMemoryLibrary)
}

func (coreMemoryLibrary *CoreMemoryLibrary) Delete() *gorm.DB {
	return database.DB.Delete(&coreMemoryLibrary)
}
