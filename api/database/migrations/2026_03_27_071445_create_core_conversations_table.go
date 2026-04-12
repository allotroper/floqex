package migrations

import (
	"database/sql"
	"encoding/json"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type CoreConversation struct {
		models.BaseModel

		UserId       *string          `gorm:"column:user_id;type:int8;nullable;index"`
		AppId        string           `gorm:"column:app_id;type:int8;not null;index"`
		Name         string           `gorm:"column:name;type:varchar(255);not null;"`
		Mode         string           `gorm:"column:mode;type:varchar(255);not null;"`
		Introduction *string          `gorm:"column:introduction;type:text;nullable"`
		Inputs       *json.RawMessage `gorm:"column:inputs;type:json;nullable"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&CoreConversation{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&CoreConversation{})
	}

	migrate.Add("2026_03_27_071445_create_core_conversations_table", up, down)
}
