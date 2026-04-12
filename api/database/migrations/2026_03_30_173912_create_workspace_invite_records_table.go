package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type WorkspaceInviteRecord struct {
		models.BaseModel

		WorkspaceId  string `gorm:"column:workspace_id;type:int8;not null;index:idx_workspace_invite_records_workspace_id"`
		InviteCodeId string `gorm:"column:invite_code_id;type:int8;not null;index:idx_workspace_invite_records_invite_code_id"`
		InviterId    string `gorm:"column:inviter_id;type:int8;not null;index:idx_workspace_invite_records_inviter_id"`
		InviteeId    string `gorm:"column:invitee_id;type:int8;not null;index:idx_workspace_invite_records_invitee_id"`
		Status       string `gorm:"column:status;type:varchar(32);not null;index:idx_workspace_invite_records_status"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&WorkspaceInviteRecord{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&WorkspaceInviteRecord{})
	}

	migrate.Add("2026_03_30_173912_create_workspace_invite_records_table", up, down)
}
