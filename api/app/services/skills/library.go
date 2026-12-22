package skills

import (
	"github.com/allotroper/floqex/api/app/services/admincatalog"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// System skills do not belong to a workspace or an individual administrator.
// A URL parameter (including "0") can never select the privileged catalog.
const systemID = "0"

type Library struct {
	db                  *gorm.DB
	workspaceID, userID string
	adminScope          string
}

func MemberLibrary(db *gorm.DB, workspaceID, userID string) Library {
	return Library{db: private(db), workspaceID: workspaceID, userID: userID}
}

// SystemLibrary is for the authenticated site management routes only.
func SystemLibrary(db *gorm.DB) Library {
	return Library{db: private(db), workspaceID: systemID, userID: systemID, adminScope: Builtin}
}

// WorkspaceAdminLibrary manages only shared skills in the selected workspace.
// Site administrators never borrow a member's user ID, even when IDs collide.
func WorkspaceAdminLibrary(db *gorm.DB, workspaceID string) Library {
	return Library{db: private(db), workspaceID: workspaceID, userID: systemID, adminScope: Workspace}
}

func (l Library) access(db *gorm.DB) (bool, error) {
	if l.adminScope == Workspace && !admincatalog.ValidWorkspaceID(l.workspaceID) {
		return false, ErrDenied
	}
	if l.adminScope != "" {
		return true, nil
	}
	return access(db, l.workspaceID, l.userID)
}

// Recheck the workspace after any object-store I/O. A workspace deleted
// while a release was uploading must not acquire orphaned records.
func (l Library) write(apply func(*gorm.DB) error) error {
	return l.db.Transaction(func(tx *gorm.DB) error {
		if l.adminScope == Workspace {
			ok, err := admincatalog.WorkspaceExists(tx.Clauses(clause.Locking{Strength: "SHARE"}), l.workspaceID)
			if err != nil {
				return err
			}
			if !ok {
				return ErrDenied
			}
		}
		return apply(tx)
	})
}

func (l Library) canEdit(scope string, manager bool) bool {
	if l.adminScope != "" {
		return scope == l.adminScope
	}
	return scope == Personal || scope == Workspace && manager
}

// The reserved owner is used for platform-created shared resources only.
func validOwner(scope, ownerID string) bool {
	if scope == Builtin {
		return ownerID == systemID
	}
	return validID(ownerID) || scope == Workspace && ownerID == systemID
}
