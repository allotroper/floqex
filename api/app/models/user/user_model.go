package user

import (
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/workspace"
	"github.com/allotroper/floqex/api/app/models/workspace_has_user"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/hash"
	"github.com/allotroper/floqex/api/library/logger"
	"gorm.io/gorm"
)

type User struct {
	models.BaseModel

	Name string `json:"name"`

	Email    *string `json:"email,omitempty"`
	Password string  `json:"-"`

	Workspaces []workspace.Workspace `json:"workspaces" gorm:"many2many:workspace_has_users;"`

	models.CommonTimestampsField
}

func (userModel *User) Create() {
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&userModel).Error; err != nil {
			return err
		}

		ws := workspace.Workspace{
			Name: userModel.Name + " 工作空间",
			Type: workspace.TypeSystem,
		}

		if err := tx.Create(&ws).Error; err != nil {
			return err
		}

		wsh := workspace_has_user.WorkspaceHasUser{
			WorkspaceId: ws.ID,
			UserId:      userModel.ID,
			Role:        workspace_has_user.RoleOwner,
			InvitedBy:   nil,
		}

		if err := tx.Create(&wsh).Error; err != nil {
			return err
		}

		userModel.Workspaces = append(userModel.Workspaces, ws)
		return nil
	})
	logger.LogIf(err)
}

func (userModel *User) ComparePassword(_password string) bool {
	return hash.BcryptCheck(_password, userModel.Password)
}

func (userModel *User) Save() (rowsAffected int64) {
	// 避免 Save() 触发 many2many 关联写入（Workspaces）
	result := database.DB.Omit("Workspaces").Save(userModel)
	return result.RowsAffected
}

func (userModel *User) Delete() (rowsAffected int64) {
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(userModel).Error; err != nil {
			return err
		}

		wsIds := models.Pluck(userModel.Workspaces, "ID")
		result := tx.Table("workspace_has_users").Where("workspace_id in ?", wsIds).Delete(&struct{}{})
		if result.Error != nil {
			return result.Error
		}
		rowsAffected = result.RowsAffected
		return nil
	})

	logger.LogIf(err)
	return
}
