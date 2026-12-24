package core_app

import (
	"fmt"
	"net/url"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/paginator"
	"github.com/gin-gonic/gin"
)

func Get(idstr string) (coreApp CoreApp) {
	database.DB.Where("id", idstr).First(&coreApp)
	return
}

func GetBy(field, value string) (coreApp CoreApp) {
	database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&coreApp)
	return
}

func GetMulti(wheres map[string]interface{}) (coreApp CoreApp) {
	database.DB.Where(wheres).First(&coreApp)
	return
}

func All() (coreApps []CoreApp) {
	database.DB.Find(&coreApps)
	return
}

func IsExist(field, value string) bool {
	var count int64
	database.DB.Model(CoreApp{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
	return count > 0
}

type ListOptions struct {
	Mode, Search, Sort string
}

type ListItem struct {
	CoreApp
	Published  bool            `json:"published"`
	AuthorName string          `json:"-"`
	ActivityAt models.ListTime `json:"-"`
}

func Paginate(c *gin.Context, perPage int, workspaceID, viewerID string, opts ListOptions) ([]ListItem, paginator.Paging, error) {
	db := database.DB.WithContext(c.Request.Context())
	// 私有草稿只参与作者的更新排序。旧应用可能没有绑定 workflow_id，只取最近的一份，避免重复计数。
	latest := models.LatestTimeSQL(db, "a.created_at", "a.updated_at", "d.updated_at", "w.updated_at", "r.last_release_at")
	rows := db.Table("core_apps AS a").
		Select("a.*, u.name AS author_name, r.id IS NOT NULL AS published, "+latest+" AS activity_at").
		Joins("LEFT JOIN users AS u ON u.id = a.user_id").
		Joins(`LEFT JOIN harness_drafts AS d ON d.workspace_id = a.workspace_id AND d.app_id = a.id
			AND a.mode = ? AND a.user_id = ?`, AppModeHarness, viewerID).
		Joins(`LEFT JOIN core_app_workflows AS w ON w.workspace_id = a.workspace_id AND w.app_id = a.id
			AND a.mode <> ? AND a.user_id = ? AND w.id = COALESCE(a.workflow_id, (
				SELECT wf.id FROM core_app_workflows AS wf WHERE wf.workspace_id = a.workspace_id AND wf.app_id = a.id
				ORDER BY wf.updated_at IS NULL, wf.updated_at DESC, wf.id DESC LIMIT 1
			))`, AppModeHarness, viewerID).
		Joins(`LEFT JOIN core_app_releases AS r ON r.workspace_id = a.workspace_id AND r.app_id = a.id
			AND r.enabled = ? AND (r.mode = a.mode OR (a.mode = ? AND r.mode = ''))`, true, AppModeWorkflow).
		Where("a.workspace_id = ?", workspaceID)

	params := url.Values{}
	switch opts.Mode {
	case AppModeHarness:
		rows = rows.Where("a.mode = ?", AppModeHarness)
	case AppModeWorkflow:
		// 旧版 normal 等非 Agent 智能体仍使用工作流编辑器。
		rows = rows.Where("a.mode <> ?", AppModeHarness)
	}
	if opts.Mode != "" {
		params.Set("mode", opts.Mode)
	}
	if opts.Search != "" {
		params.Set("q", opts.Search)
	}
	if opts.Sort != "" {
		params.Set("sort", opts.Sort)
	}
	var apps []ListItem
	pager, err := models.PaginateResources(c, rows, &apps, perPage, params)
	return apps, pager, err
}
