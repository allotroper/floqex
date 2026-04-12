package core_message

import (
	"encoding/json"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/user"
	"github.com/allotroper/floqex/api/library/database"
)

type CoreMessage struct {
	models.BaseModel

	AppId          string           `json:"app_id"`
	UserId         *string          `json:"user_id"`
	ConversationId string           `json:"conversation_id"`
	Role           string           `json:"role"`
	Content        string           `json:"content"`
	IsFinal        bool             `json:"is_final"`
	Inputs         *json.RawMessage `json:"inputs"`

	App  core_app.CoreApp `gorm:"foreignKey:AppId;references:ID" json:"app"`
	User *user.User       `gorm:"foreignKey:UserId;references:ID" json:"user"`

	models.CommonTimestampsField
}

func (coreMessage *CoreMessage) Create() {
	database.DB.Create(&coreMessage)
}

func (coreMessage *CoreMessage) Save() (rowsAffected int64) {
	result := database.DB.Save(&coreMessage)
	return result.RowsAffected
}

func (coreMessage *CoreMessage) Delete() (rowsAffected int64) {
	result := database.DB.Delete(&coreMessage)
	return result.RowsAffected
}
