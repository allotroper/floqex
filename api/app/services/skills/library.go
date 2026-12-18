package skills

import "gorm.io/gorm"

// System skills do not belong to a workspace or an individual administrator.
// A URL parameter (including "0") can never select the privileged catalog.
const systemID = "0"

type Library struct {
	db                  *gorm.DB
	workspaceID, userID string
	system              bool
}

func MemberLibrary(db *gorm.DB, workspaceID, userID string) Library {
	return Library{db: private(db), workspaceID: workspaceID, userID: userID}
}

// SystemLibrary is for the authenticated site management routes only.
func SystemLibrary(db *gorm.DB) Library {
	return Library{db: private(db), workspaceID: systemID, userID: systemID, system: true}
}

func (l Library) access(db *gorm.DB) (bool, error) {
	if l.system {
		return true, nil
	}
	return access(db, l.workspaceID, l.userID)
}

func (l Library) canEdit(scope string, manager bool) bool {
	if l.system {
		return scope == Builtin
	}
	return scope == Personal || scope == Workspace && manager
}
