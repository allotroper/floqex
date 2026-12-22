// Package admincatalog lists the workspaces available for site administration.
package admincatalog

import (
	"strconv"
	"strings"

	"github.com/allotroper/floqex/api/app/models/workspace"
	"gorm.io/gorm"
)

func ValidWorkspaceID(id string) bool {
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}

// WorkspaceExists accepts a row lock from the caller's write transaction.
// Zero is reserved for the system catalog and is never a workspace target.
func WorkspaceExists(db *gorm.DB, id string) (bool, error) {
	if !ValidWorkspaceID(id) {
		return false, nil
	}
	var row workspace.Workspace
	result := db.Select("id").Where("id=?", id).Limit(1).Find(&row)
	return result.RowsAffected == 1, result.Error
}

type Search struct {
	Page        int    `form:"page,default=1" binding:"min=1,max=10000000"`
	PerPage     int    `form:"per_page,default=20" binding:"min=1,max=100"`
	Keyword     string `form:"keyword" binding:"max=255"`
	WorkspaceID string `form:"workspace_id"`
}

type Workspace struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	SkillCount int64  `json:"skill_count"`
	MCPCount   int64  `json:"mcp_count"`
	ToolCount  int64  `json:"tool_count"`
}

type Page struct {
	Items []Workspace `json:"items"`
	Total int64       `json:"total"`
}

var escapeLike = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

// Count owned resources, including drafts and disabled items. Separate
// projections prevent multiple tools on a connection from multiplying counts.
func List(db *gorm.DB, search Search) (Page, error) {
	q := db.Model(&workspace.Workspace{}).Where("workspaces.id>0")
	if search.WorkspaceID != "" {
		q = q.Where("workspaces.id=?", search.WorkspaceID)
	}
	if keyword := strings.TrimSpace(search.Keyword); keyword != "" {
		match := "%" + escapeLike.Replace(strings.ToLower(keyword)) + "%"
		filter := db.Where("LOWER(workspaces.name) LIKE ? ESCAPE '!'", match)
		if ValidWorkspaceID(keyword) {
			filter = filter.Or("workspaces.id=?", keyword)
		}
		q = q.Where(filter)
	}
	page := Page{Items: []Workspace{}}
	if err := q.Count(&page.Total).Error; err != nil {
		return Page{}, err
	}
	if page.Total == 0 {
		return page, nil
	}
	err := q.Select(`workspaces.id, workspaces.name,
        (SELECT COUNT(*) FROM skills s WHERE s.workspace_id=workspaces.id
           AND s.scope='workspace' AND s.archived=false) AS skill_count,
        (SELECT COUNT(*) FROM mcp_connections c WHERE c.workspace_id=workspaces.id) AS mcp_count,
        (SELECT COUNT(*) FROM mcp_connections c
           JOIN mcp_tools t ON t.connection_id=c.id AND t.generation=c.generation AND t.present=true
           JOIN mcp_tool_versions v ON v.id=t.version_id AND v.tool_id=t.id
           WHERE c.workspace_id=workspaces.id) AS tool_count`).
		Order("workspaces.id DESC").Offset((search.Page - 1) * search.PerPage).Limit(search.PerPage).Scan(&page.Items).Error
	return page, err
}
