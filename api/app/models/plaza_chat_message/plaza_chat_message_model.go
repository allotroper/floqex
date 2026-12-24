package plaza_chat_message

import (
	"encoding/json"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"

	"gorm.io/gorm"
)

const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
)

type PlazaChatMessage struct {
	models.BaseModel

	WorkspaceId  string `json:"workspace_id" gorm:"column:workspace_id;type:int8;not null;index"`
	AppId        string `json:"app_id" gorm:"column:app_id;type:int8;not null;index"`
	AppReleaseId string `json:"app_release_id" gorm:"column:app_release_id;type:int8;not null;index"`

	ConversationId string          `json:"conversation_id" gorm:"column:conversation_id;type:int8;not null;index"`
	RunID          *string         `json:"run_id,omitempty" gorm:"type:int8"`
	Attachments    json.RawMessage `json:"attachments,omitempty" gorm:"-"`
	IncludeSteps   *bool           `json:"include_steps,omitempty" gorm:"-"`

	Role    string `json:"role" gorm:"column:role;type:varchar(32);not null;index"`
	Content string `json:"content" gorm:"column:content;type:text;not null"`
	IsFinal bool   `json:"is_final" gorm:"column:is_final;not null;default:true;index"`

	Inputs *json.RawMessage `json:"inputs" gorm:"column:inputs;type:json;nullable"`

	models.CommonTimestampsField
}

func (PlazaChatMessage) TableName() string {
	return "plaza_chat_messages"
}

func (plazaChatMessage *PlazaChatMessage) Create() *gorm.DB {
	return database.DB.Create(&plazaChatMessage)
}

func (plazaChatMessage *PlazaChatMessage) Save() *gorm.DB {
	return database.DB.Save(&plazaChatMessage)
}

func (plazaChatMessage *PlazaChatMessage) Delete() *gorm.DB {
	return database.DB.Delete(&plazaChatMessage)
}
