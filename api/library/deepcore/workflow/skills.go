package workflow

import (
	"errors"

	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
	"gorm.io/gorm"
)

// PrepareSkills validates references for saving and publishing. On a fresh
// run graph it also fixes the versions used until this run completes.
func (g *Graph) PrepareSkills(db *gorm.DB, workspaceID, userID string) error {
	if g == nil {
		return errors.New("工作流画板为空")
	}
	latest := make(map[string]string)
	for _, n := range g.Nodes {
		if node, ok := n.(*llm.Node); ok {
			if err := node.PinSkills(db, workspaceID, userID, latest); err != nil {
				return err
			}
		}
	}
	return nil
}
