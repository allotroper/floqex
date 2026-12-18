package llm

import (
	"context"
	"strings"

	"github.com/allotroper/floqex/api/app/services/skills"
	"github.com/allotroper/floqex/api/library/database"
	nodeutils "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
	"gorm.io/gorm"
)

var errSkill = nodeutils.FieldError("skill_bindings", "LLM 节点的技能不可用，请检查绑定的版本和使用权限")

// PinSkills uses the authenticated actor, never IDs in the submitted graph.
// Only the original bindings are serialized into drafts or releases.
func (node *Node) PinSkills(db *gorm.DB, workspaceID, userID string, latest map[string]string) error {
	node.pinnedSkills = nil
	if len(node.SkillBindings) == 0 {
		return nil
	}
	for _, b := range node.SkillBindings {
		if b.Mode != skills.Always {
			return nodeutils.FieldError("skill_bindings", "工作流 LLM 节点仅支持常驻技能")
		}
	}
	resolved, err := skills.Inspect(db, workspaceID, userID, node.SkillBindings, false)
	if err != nil || len(resolved) != len(node.SkillBindings) {
		return errSkill
	}
	for i, s := range resolved {
		if len(s.RequiredToolIDs) > 0 {
			return nodeutils.FieldError("skill_bindings", "当前工作流节点不具备技能要求的 MCP 工具授权")
		}
		b := s.Binding
		if node.SkillBindings[i].FollowLatest {
			// A concurrent publication must not yield two different versions
			// of the same auto-followed skill within one graph execution.
			if id, ok := latest[b.SkillID]; ok {
				b.VersionID = id
			} else {
				latest[b.SkillID] = b.VersionID
			}
		}
		node.pinnedSkills = append(node.pinnedSkills, b)
	}
	return nil
}

func (node *Node) systemPrompt(ctx context.Context) (string, error) {
	if len(node.SkillBindings) == 0 {
		return node.SystemPrompt, nil
	}
	if len(node.pinnedSkills) != len(node.SkillBindings) {
		return "", errSkill
	}
	// Recheck access when the node is reached. Append the body only after
	// workflow variable substitution, so a skill cannot read the graph bus.
	resolved, err := skills.Resolve(database.DB.WithContext(ctx), node.WorkspaceID, node.UserID, node.pinnedSkills, false)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil || len(resolved) != len(node.pinnedSkills) {
		return "", errSkill
	}
	var out strings.Builder
	out.WriteString(node.SystemPrompt)
	for _, s := range resolved {
		if len(s.RequiredToolIDs) > 0 {
			return "", errSkill
		}
		out.WriteString("\n\n## 技能 · ")
		out.WriteString(s.Name)
		out.WriteString("\n")
		out.WriteString(s.Body)
	}
	return out.String(), nil
}
