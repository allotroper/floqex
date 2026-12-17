package core_app

import (
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"
	"gorm.io/gorm"
)

const AppModeNormal = "normal"
const AppModeWorkflow = "workflow"
const AppModeHarness = "harness"

type CoreApp struct {
	models.BaseModel

	WorkspaceId string  `json:"workspace_id"`
	UserId      *string `json:"user_id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Mode        string  `json:"mode"`
	WorkflowId  *string `json:"workflow_id"`

	CreatorName string `json:"creator_name" gorm:"-"`

	models.CommonTimestampsField
}

func (coreApp *CoreApp) Create() {
	database.DB.Create(&coreApp)
}

func (coreApp *CoreApp) Save() *gorm.DB {
	return database.DB.Save(&coreApp)
}

func (coreApp *CoreApp) Delete() *gorm.DB {
	return database.DB.Delete(&coreApp)
}
