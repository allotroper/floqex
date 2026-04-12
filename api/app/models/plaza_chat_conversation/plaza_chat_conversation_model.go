package plaza_chat_conversation

import (
	"encoding/json"
	"time"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"

	"gorm.io/gorm"
)

type PlazaChatConversation struct {
	models.BaseModel

	WorkspaceId string  `json:"workspace_id" gorm:"column:workspace_id;type:int8;not null;index"`
	UserId      *string `json:"user_id" gorm:"column:user_id;type:int8;nullable;index"`

	AppId        string `json:"app_id" gorm:"column:app_id;type:int8;not null;index"`
	AppReleaseId string `json:"app_release_id" gorm:"column:app_release_id;type:int8;not null;index"`

	Title string `json:"title" gorm:"column:title;type:varchar(255);not null;default:''"`
	Mode  string `json:"mode" gorm:"column:mode;type:varchar(64);not null;default:'chat'"`

	Inputs *json.RawMessage `json:"inputs" gorm:"column:inputs;type:jsonb;not null;default:'{}'"`

	LastMessageAt *time.Time `json:"last_message_at" gorm:"column:last_message_at;nullable;index"`

	models.CommonTimestampsField
}

func (PlazaChatConversation) TableName() string {
	return "plaza_chat_conversations"
}

func (plazaChatConversation *PlazaChatConversation) Create() *gorm.DB {
	return database.DB.Create(&plazaChatConversation)
}

func (plazaChatConversation *PlazaChatConversation) Save() *gorm.DB {
	return database.DB.Save(&plazaChatConversation)
}

func (plazaChatConversation *PlazaChatConversation) Delete() *gorm.DB {
	return database.DB.Delete(&plazaChatConversation)
}
