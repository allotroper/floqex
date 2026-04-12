package workspace_invite_code

import (
	"time"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"
)

type WorkspaceInviteCode struct {
	models.BaseModel

	WorkspaceId string     `json:"workspace_id"`
	Code        string     `json:"code"`
	CreatedBy   string     `json:"created_by"`
	ExpiredAt   *time.Time `json:"expired_at"`
	MaxUses     int        `json:"max_uses"`
	UsedCount   int        `json:"used_count"`

	models.CommonTimestampsField
}

func (inviteCode *WorkspaceInviteCode) Create() {
	database.DB.Create(&inviteCode)
}

func (inviteCode *WorkspaceInviteCode) Save() (rowsAffected int64) {
	result := database.DB.Save(&inviteCode)
	return result.RowsAffected
}

func (inviteCode *WorkspaceInviteCode) Delete() (rowsAffected int64) {
	result := database.DB.Delete(&inviteCode)
	return result.RowsAffected
}

