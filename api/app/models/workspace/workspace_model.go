package workspace

import (
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"
)

const TypeSystem = "system"
const TypeCustom = "custom"

type Workspace struct {
	models.BaseModel

	Name string `json:"name"`
	Type string `json:"type"`

	models.CommonTimestampsField
}

func (workspace *Workspace) Create() {
	database.DB.Create(&workspace)
}

func (workspace *Workspace) Save() (rowsAffected int64) {
	result := database.DB.Save(&workspace)
	return result.RowsAffected
}

func (workspace *Workspace) Delete() (rowsAffected int64) {
	result := database.DB.Delete(&workspace)
	return result.RowsAffected
}
