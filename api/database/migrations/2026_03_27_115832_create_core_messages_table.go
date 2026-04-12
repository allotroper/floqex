package migrations

import (
	"database/sql"
	"encoding/json"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type CoreMessage struct {
		models.BaseModel

		AppId          string           `gorm:"column:app_id;type:int8;not null;index"`
		UserId         *string          `gorm:"column:user_id;type:int8;nullable;index"`
		ConversationId string           `gorm:"column:conversation_id;type:int8;not null;index"`
		Role           string           `gorm:"column:role;type:varchar(32);not null;index"`
		Content        string           `gorm:"column:content;type:text;not null"`
		IsFinal        bool             `gorm:"column:is_final;not null;default:true;index"`
		Inputs         *json.RawMessage `gorm:"column:inputs;type:json;nullable"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&CoreMessage{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&CoreMessage{})
	}

	migrate.Add("2026_03_27_115832_create_core_messages_table", up, down)
}
