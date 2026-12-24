// Package files manages completed knowledge base uploads. Only the platform
// administrator can also list metadata for private chat attachments.
package files

import (
	"github.com/allotroper/floqex/api/app/models/upload_storage"
	"github.com/allotroper/floqex/api/app/models/workspace_has_user"
	"gorm.io/gorm"
)

func membership(db *gorm.DB, workspaceID, userID string) *gorm.DB {
	return db.Table("workspace_has_users AS m").
		Joins("JOIN workspaces AS w ON w.id = m.workspace_id").
		Where("m.workspace_id = ? AND m.user_id = ?", workspaceID, userID)
}

// CanManageWorkspace distinguishes ordinary members from missing or invalid memberships.
func CanManageWorkspace(db *gorm.DB, workspaceID, userID string) (bool, error) {
	if workspaceID == "" || userID == "" {
		return false, gorm.ErrRecordNotFound
	}
	var roles []string
	if err := membership(db, workspaceID, userID).Distinct().Pluck("m.role", &roles).Error; err != nil {
		return false, err
	}
	if len(roles) != 1 {
		return false, gorm.ErrRecordNotFound
	}
	switch roles[0] {
	case workspace_has_user.RoleOwner, workspace_has_user.RoleAdmin:
		return true, nil
	case workspace_has_user.RoleMember:
		return false, nil
	default:
		return false, gorm.ErrRecordNotFound
	}
}

type Manager struct {
	files *gorm.DB
	all   bool
	admin bool
}

func completed(db *gorm.DB) *gorm.DB {
	return db.Model(&upload_storage.UploadStorage{}).
		Where("upload_storages.type = ? AND upload_storages.hash <> '' AND upload_storages.file_size > 0 AND upload_storages.path <> ''", "datasets")
}

// Admin is only used behind the independent admin login and setup checks.
func Admin(db *gorm.DB) Manager {
	return Manager{files: completed(db).Session(&gorm.Session{}), all: true, admin: true}
}

func Workspace(db *gorm.DB, workspaceID, userID string) (Manager, error) {
	all, err := CanManageWorkspace(db, workspaceID, userID)
	if err != nil {
		return Manager{}, err
	}
	// Include the membership check in each statement, including mutations,
	// so leaving or losing a role cannot extend a previously granted scope.
	member := membership(db, workspaceID, userID).Select("1")
	query := completed(db).Where("upload_storages.workspace_id = ?", workspaceID)
	if all {
		member = member.Where("m.role IN ?", []string{workspace_has_user.RoleOwner, workspace_has_user.RoleAdmin})
	} else {
		member = member.Where("m.role = ?", workspace_has_user.RoleMember)
		query = query.Where("upload_storages.user_id = ?", userID)
	}
	query = query.Where("EXISTS (?)", member)
	return Manager{files: query.Session(&gorm.Session{}), all: all}, nil
}
