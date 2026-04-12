package migrations

import (
	"database/sql"
	"time"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type WorkspaceInviteCode struct {
		models.BaseModel

		WorkspaceId string     `gorm:"column:workspace_id;type:int8;not null;index:idx_workspace_invite_codes_workspace_id_and_created_by"`
		Code        string     `gorm:"column:code;type:varchar(32);not null;uniqueIndex:idx_workspace_invite_codes_code"`
		CreatedBy   string     `gorm:"column:created_by;type:int8;not null;index:idx_workspace_invite_codes_workspace_id_and_created_by"`
		ExpiredAt   *time.Time `gorm:"column:expired_at;index:idx_workspace_invite_codes_expired_at"`
		MaxUses     int        `gorm:"column:max_uses;type:int;not null;default:0"`
		UsedCount   int        `gorm:"column:used_count;type:int;not null;default:0"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&WorkspaceInviteCode{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&WorkspaceInviteCode{})
	}

	migrate.Add("2026_03_30_125633_create_workspace_invite_codes_table", up, down)
}
