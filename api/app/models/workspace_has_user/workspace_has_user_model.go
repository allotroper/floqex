package workspace_has_user

import (
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"
)

const RoleMember = "member"
const RoleAdmin = "manager"
const RoleOwner = "owner"

type WorkspaceHasUser struct {
	models.BaseModel

	WorkspaceId string  `json:"-"`
	UserId      string  `json:"-"`
	Role        string  `json:"-"`
	InvitedBy   *string `json:"-"`

	models.CommonTimestampsField
}

func (workspaceHasUser *WorkspaceHasUser) Create() {
	database.DB.Create(&workspaceHasUser)
}

func (workspaceHasUser *WorkspaceHasUser) Save() (rowsAffected int64) {
	result := database.DB.Save(&workspaceHasUser)
	return result.RowsAffected
}

func (workspaceHasUser *WorkspaceHasUser) Delete() (rowsAffected int64) {
	result := database.DB.Delete(&workspaceHasUser)
	return result.RowsAffected
}
