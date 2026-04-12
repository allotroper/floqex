package workspace_invite_record

import (
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"
)

const (
	StatusPending  = "pending"
	StatusAccepted = "accepted"
	StatusRejected = "rejected"
)

type WorkspaceInviteRecord struct {
	models.BaseModel

	WorkspaceId  string `json:"workspace_id"`
	InviteCodeId string `json:"invite_code_id"`
	InviterId    string `json:"inviter_id"`
	InviteeId    string `json:"invitee_id"`
	Status       string `json:"status"`

	models.CommonTimestampsField
}

func (record *WorkspaceInviteRecord) Create() {
	database.DB.Create(&record)
}

func (record *WorkspaceInviteRecord) Save() (rowsAffected int64) {
	result := database.DB.Save(&record)
	return result.RowsAffected
}

func (record *WorkspaceInviteRecord) Delete() (rowsAffected int64) {
	result := database.DB.Delete(&record)
	return result.RowsAffected
}
