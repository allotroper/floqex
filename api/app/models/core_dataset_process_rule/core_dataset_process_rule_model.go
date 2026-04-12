package core_dataset_process_rule

import (
	"encoding/json"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
)

type CoreDatasetProcessRule struct {
	models.BaseModel

	DatasetId string           `json:"dataset_id"`
	UserId    string           `json:"user_id"`
	Mode      string           `json:"mode"` // manual, hierarchical, automatic
	Rules     *json.RawMessage `json:"-"`

	knowledge.ProcessRule `json:"rules" gorm:"-"`

	models.CommonTimestampsField
}

func (coreDatasetProcessRule *CoreDatasetProcessRule) Create() {
	database.DB.Create(&coreDatasetProcessRule)
}

func (coreDatasetProcessRule *CoreDatasetProcessRule) Save() (rowsAffected int64) {
	result := database.DB.Save(&coreDatasetProcessRule)
	return result.RowsAffected
}

func (coreDatasetProcessRule *CoreDatasetProcessRule) Delete() (rowsAffected int64) {
	result := database.DB.Delete(&coreDatasetProcessRule)
	return result.RowsAffected
}
