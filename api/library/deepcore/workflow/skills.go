package workflow

import (
	"errors"

	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
	"gorm.io/gorm"
)

// PrepareSkills validates references for saving and publishing. On a fresh
// run graph it also fixes the versions used until this run completes.
func (g *Graph) PrepareSkills(db *gorm.DB, workspaceID, userID string) error {
	return g.PreparePinnedSkills(db, workspaceID, userID, make(map[string]string))
}

// PreparePinnedSkills shares auto-followed versions across every workflow
// executed by a parent run. PinSkills still checks live permissions.
func (g *Graph) PreparePinnedSkills(db *gorm.DB, workspaceID, userID string, latest map[string]string) error {
	if g == nil {
		return errors.New("工作流画板为空")
	}

	for _, n := range g.Nodes {
		if node, ok := n.(*llm.Node); ok {
			if err := node.PinSkills(db, workspaceID, userID, latest); err != nil {
				return err
			}
		}
	}
	return nil
}
