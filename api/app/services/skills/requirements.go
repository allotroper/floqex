package skills

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/allotroper/floqex/api/app/services/mcp"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrRequiredTool = fmt.Errorf("%w: required MCP tool unavailable", ErrInvalid)

func validTools(ids []string) bool {
	if len(ids) > 16 {
		return false
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !validID(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func toolManifest(ids []string) string {
	if len(ids) == 0 {
		return "[]"
	}
	raw, _ := json.Marshal(ids)
	return string(raw)
}

func parseTools(data string) ([]string, error) {
	var ids []string
	if json.Unmarshal([]byte(data), &ids) != nil || ids == nil || !validTools(ids) {
		return nil, ErrStorage
	}
	return ids, nil
}

// The catalog validates reviewed definitions only. A dependency is
// never a grant or evidence of the caller's credentials. Lock the connections
// during final publication so a concurrent resync cannot change the decision.
func (l Library) checkTools(db *gorm.DB, ids []string, lock bool) error {
	if len(ids) == 0 {
		return nil
	}
	spaces := []string{mcp.SystemWorkspaceID}
	if l.adminScope != Builtin {
		spaces = append(spaces, l.workspaceID)
	}
	var bindings []mcp.Binding
	q := db.Table("mcp_connections AS c").
		Select("t.id AS tool_id,t.connection_id").
		Joins("JOIN mcp_tools AS t ON t.connection_id=c.id").
		Where("c.workspace_id IN ? AND t.id IN ?", spaces, ids).
		Order("c.id, t.id")
	if lock {
		q = q.Clauses(clause.Locking{Strength: "SHARE", Table: clause.Table{Name: "c"}})
	}
	if err := q.Find(&bindings).Error; err != nil {
		return err
	}
	if len(bindings) != len(ids) {
		return ErrRequiredTool
	}
	for _, b := range bindings {
		b.FollowLatest = true
		var err error
		switch l.adminScope {
		case Builtin:
			_, err = mcp.ResolveSystem(db, b)
		case Workspace:
			_, err = mcp.ResolveWorkspaceTools(db, l.workspaceID, b)
		default:
			_, err = mcp.Resolve(db, l.workspaceID, l.userID, b)
		}
		if err != nil {
			if errors.Is(err, mcp.ErrDenied) || errors.Is(err, mcp.ErrInvalid) {
				return ErrRequiredTool
			}
			return err
		}
	}
	return nil
}
