package core_conversation

import (
	"encoding/json"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/user"
	"github.com/allotroper/floqex/api/library/database"
)

type CoreConversation struct {
	models.BaseModel

	UserId       *string          `json:"user_id"`
	AppId        string           `json:"app_id"`
	Name         string           `json:"name"`
	Mode         string           `json:"mode"`
	Introduction *string          `json:"introduction"`
	Inputs       *json.RawMessage `json:"inputs"`

	App  core_app.CoreApp `gorm:"foreignKey:AppId;references:ID" json:"app"`
	User *user.User       `gorm:"foreignKey:UserId;references:ID" json:"user"`

	models.CommonTimestampsField
}

func (coreConversation *CoreConversation) Create() {
	database.DB.Create(&coreConversation)
}

func (coreConversation *CoreConversation) Save() (rowsAffected int64) {
	result := database.DB.Save(&coreConversation)
	return result.RowsAffected
}

func (coreConversation *CoreConversation) Delete() (rowsAffected int64) {
	result := database.DB.Delete(&coreConversation)
	return result.RowsAffected
}
