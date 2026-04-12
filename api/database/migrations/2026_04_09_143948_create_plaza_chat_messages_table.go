package migrations

import (
	"database/sql"
	"encoding/json"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type PlazaChatMessage struct {
		models.BaseModel

		WorkspaceId  string `gorm:"column:workspace_id;type:int8;not null;index"`
		AppId        string `gorm:"column:app_id;type:int8;not null;index"`
		AppReleaseId string `gorm:"column:app_release_id;type:int8;not null;index"`

		ConversationId string `gorm:"column:conversation_id;type:int8;not null;index"`

		Role    string `gorm:"column:role;type:varchar(32);not null;index"`
		Content string `gorm:"column:content;type:text;not null"`
		IsFinal bool   `gorm:"column:is_final;not null;default:true;index"`

		Inputs *json.RawMessage `gorm:"column:inputs;type:json;nullable"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&PlazaChatMessage{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&PlazaChatMessage{})
	}

	migrate.Add("2026_04_09_143948_create_plaza_chat_messages_table", up, down)
}
