package core_dataset

import (
	"encoding/json"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_dataset_collection"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
)

type CoreDataset struct {
	models.BaseModel

	WorkspaceId     string           `json:"workspace_id"`
	UserId          string           `json:"user_id"`
	Name            string           `json:"name"`
	Description     string           `json:"description"`
	Provider        string           `json:"provider"`
	Model           *string          `json:"model"`
	Source          string           `json:"source"`
	IndexingMethod  string           `json:"indexing_method"`
	RetrievalMethod *json.RawMessage `json:"-"`
	CollectionId    *string          `json:"collection_id"`

	RetrievalMethodStruct *knowledge.RetrievalMethod `json:"retrieval_method" gorm:"-"`

	Collection *core_dataset_collection.CoreDatasetCollection `json:"collection,omitempty" gorm:"foreignKey:CollectionId;references:ID"`

	DocumentCount int64  `json:"document_count" gorm:"-"`
	CreatorName   string `json:"creator_name" gorm:"-"`

	models.CommonTimestampsField
}

func (coreDataset *CoreDataset) Create() {
	database.DB.Create(&coreDataset)
}

func (coreDataset *CoreDataset) Save() (rowsAffected int64) {
	result := database.DB.Save(&coreDataset)
	return result.RowsAffected
}

func (coreDataset *CoreDataset) Delete() (rowsAffected int64) {
	result := database.DB.Delete(&coreDataset)
	return result.RowsAffected
}
