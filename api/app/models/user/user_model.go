package user

import (
	"time"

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

	Email              *string    `json:"email,omitempty"`
	Password           string     `json:"-"`
	DisabledAt         *time.Time `json:"-"`
	MustChangePassword bool       `json:"must_change_password" gorm:"not null;default:false"`
	SessionVersion     int64      `json:"-" gorm:"not null;default:0"`

	Workspaces []workspace.Workspace `json:"workspaces" gorm:"many2many:workspace_has_users;"`

	models.CommonTimestampsField
}

func (userModel *User) Create() error {
	created := *userModel
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit("Workspaces").Create(&created).Error; err != nil {
			return err
		}

		ws := workspace.Workspace{
			Name: created.Name + " 工作空间",
			Type: workspace.TypeSystem,
		}

		if err := tx.Create(&ws).Error; err != nil {
			return err
		}

		wsh := workspace_has_user.WorkspaceHasUser{
			WorkspaceId: ws.ID,
			UserId:      created.ID,
			Role:        workspace_has_user.RoleOwner,
			InvitedBy:   nil,
		}

		if err := tx.Create(&wsh).Error; err != nil {
			return err
		}

		created.Workspaces = []workspace.Workspace{ws}
		return nil
	})
	if err == nil {
		*userModel = created
	}
	return err
}

func (userModel *User) ComparePassword(_password string) bool {
	return hash.BcryptCheck(_password, userModel.Password)
}

// UpdatePassword revokes all previous sessions in the same update. A stale
// request cannot replace a newer password or undo an intervening disable.
func (userModel *User) UpdatePassword(password string, mustChange bool) error {
	hashed, err := hashPassword(password)
	if err != nil {
		return err
	}
	query := database.DB.Model(&User{}).
		Where("id = ? AND session_version = ?", userModel.ID, userModel.SessionVersion)
	if userModel.Email != nil {
		query = query.Where("email = ?", *userModel.Email)
	}
	result := query.Updates(map[string]any{
		"password":             hashed,
		"must_change_password": mustChange,
		"session_version":      gorm.Expr("session_version + 1"),
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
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
