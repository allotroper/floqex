package migrations

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type PlazaChatConversation struct {
		models.BaseModel

		WorkspaceId string  `gorm:"column:workspace_id;type:int8;not null;index"`
		UserId      *string `gorm:"column:user_id;type:int8;nullable;index"`

		AppId        string `gorm:"column:app_id;type:int8;not null;index"`
		AppReleaseId string `gorm:"column:app_release_id;type:int8;not null;index"`

		Title string `gorm:"column:title;type:varchar(255);not null;default:''"`
		Mode  string `gorm:"column:mode;type:varchar(64);not null;default:'chat'"`

		Inputs *json.RawMessage `gorm:"column:inputs;type:jsonb;not null;default:'{}'"`

		LastMessageAt *time.Time `gorm:"column:last_message_at;nullable;index"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&PlazaChatConversation{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&PlazaChatConversation{})
	}

	migrate.Add("2026_04_09_143937_create_plaza_chat_conversations_table", up, down)
}
