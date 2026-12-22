package admin

import (
	"strings"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/services/admincatalog"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/gin-gonic/gin"
)

func CatalogWorkspaces(c *gin.Context) {
	var query admincatalog.Search
	if c.ShouldBindQuery(&query) != nil || !utf8.ValidString(query.Keyword) || strings.ContainsRune(query.Keyword, 0) ||
		(query.WorkspaceID != "" && !admincatalog.ValidWorkspaceID(query.WorkspaceID)) {
		response.ValidationError(c, map[string][]string{"query": {"无效的分页或工作空间筛选条件"}})
		return
	}
	page, err := admincatalog.List(database.DB.WithContext(c.Request.Context()), query)
	if err != nil {
		response.Abort500(c, "无法读取工作空间资源列表")
		return
	}
	response.Data(c, page)
}

// RequireCatalogWorkspace runs after the site administrator checks. The
// resource handlers still constrain every lookup to this workspace.
func RequireCatalogWorkspace(c *gin.Context) {
	ok, err := admincatalog.WorkspaceExists(database.DB.WithContext(c.Request.Context()), c.Param("workspace_id"))
	if err != nil {
		response.Abort500(c, "无法确认工作空间状态")
		return
	}
	if !ok {
		response.Abort404(c, "工作空间不存在")
		return
	}
	c.Next()
}
