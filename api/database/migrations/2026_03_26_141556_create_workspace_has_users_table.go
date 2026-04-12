package migrations

import (
	"database/sql"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type WorkspaceHasUser struct {
		models.BaseModel

		WorkspaceId string  `gorm:"column:workspace_id;type:int8;index;not null"`
		UserId      string  `gorm:"column:user_id;type:int8;index;not null"`
		Role        string  `gorm:"column:role;type:varchar(255);not null;default:member"`
		InvitedBy   *string `gorm:"column:invited_by;type:int8;nullable"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&WorkspaceHasUser{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&WorkspaceHasUser{})
	}

	migrate.Add("2026_03_26_141556_create_workspace_has_users_table", up, down)
}
