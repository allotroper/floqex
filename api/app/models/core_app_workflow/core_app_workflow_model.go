package core_app_workflow

import (
	"encoding/json"
	"gorm.io/gorm"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
)

type CoreAppWorkflow struct {
	models.BaseModel

	WorkspaceId string           `json:"workspace_id"`
	AppId       string           `json:"app_id"`
	Type        string           `json:"type"`
	Graph       *json.RawMessage `json:"-"`
	GraphData   *workflow.Graph  `json:"graph" gorm:"-"`

	models.CommonTimestampsField
}

func (coreAppWorkflow *CoreAppWorkflow) Create() *gorm.DB {
	return database.DB.Create(&coreAppWorkflow)
}

func (coreAppWorkflow *CoreAppWorkflow) Save() *gorm.DB {
	return database.DB.Save(&coreAppWorkflow)
}

func (coreAppWorkflow *CoreAppWorkflow) Delete() *gorm.DB {
	return database.DB.Delete(&coreAppWorkflow)
}
