package workspace_invite_code

import (
	"github.com/allotroper/floqex/api/library/database"
)

func Get(id string) (code WorkspaceInviteCode) {
	database.DB.Where("id = ?", id).First(&code)
	return
}

func GetMulti(wheres map[string]interface{}) (code WorkspaceInviteCode) {
	database.DB.Where(wheres).First(&code)
	return
}

func GetByWorkspaceAndCreator(workspaceId, createdBy string) (code WorkspaceInviteCode) {
	database.DB.Where("workspace_id = ? AND created_by = ?", workspaceId, createdBy).First(&code)
	return
}

func GetByCode(codeStr string) (code WorkspaceInviteCode) {
	database.DB.Where("code = ?", codeStr).First(&code)
	return
}
