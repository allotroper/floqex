package workspace_invite_record

import (
	"github.com/allotroper/floqex/api/library/database"
)

func Get(id string) (record WorkspaceInviteRecord) {
	database.DB.Where("id = ?", id).First(&record)
	return
}

func GetMulti(wheres map[string]interface{}) (record WorkspaceInviteRecord) {
	database.DB.Where(wheres).First(&record)
	return
}

func ListByWorkspace(workspaceId string) (records []WorkspaceInviteRecord) {
	database.DB.Where("workspace_id = ?", workspaceId).Order("created_at DESC").Find(&records)
	return
}
