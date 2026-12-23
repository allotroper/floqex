package core_app

import (
	"fmt"
	"net/url"
	"strings"
	"time"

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
	Published                          bool       `json:"published"`
	AuthorName                         string     `json:"-"`
	AgentAt, WorkflowAt, LastReleaseAt *time.Time `json:"-"`
}

func Paginate(c *gin.Context, perPage int, workspaceID, viewerID string, opts ListOptions) ([]ListItem, paginator.Paging, error) {
	db := database.DB.WithContext(c.Request.Context())
	// 私有草稿只参与作者的更新排序。旧应用可能没有绑定 workflow_id，只取最近的一份，避免重复计数。
	rows := db.Table("core_apps AS a").
		Select(`a.*, u.name AS author_name, d.updated_at AS agent_at, w.updated_at AS workflow_at,
			r.last_release_at, r.id IS NOT NULL AS published`).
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
		escaped := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(opts.Search)
		rows = rows.Where("LOWER(a.name) LIKE LOWER(?) ESCAPE '!'", "%"+escaped+"%")
		params.Set("q", opts.Search)
	}
	if opts.Sort != "" {
		params.Set("sort", opts.Sort)
	}
	baseURL := c.Request.URL.Path
	if len(params) > 0 {
		baseURL += "?" + params.Encode()
	}

	// 分页器在主排序后追加 id DESC，保证相同时间下的翻页顺序稳定。
	order := "created_at IS NULL, created_at DESC"
	if opts.Sort == "updated_at" {
		greatest := "GREATEST"
		if db.Dialector.Name() == "sqlite" {
			greatest = "MAX"
		}
		order = greatest + `(COALESCE(created_at, '0001-01-01'), COALESCE(updated_at, '0001-01-01'),
			COALESCE(agent_at, '0001-01-01'), COALESCE(workflow_at, '0001-01-01'), COALESCE(last_release_at, '0001-01-01')) DESC`
	}
	query := db.Table("(?) AS app_list", rows).Order(order)
	var apps []ListItem
	pager := paginator.Paginate(c, query, &apps, baseURL, perPage, false)
	return apps, pager, query.Error
}
