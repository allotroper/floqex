package plaza

import (
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/library/database"
)

// ReleasedAppRow 广场应用列表单行（发布记录 + 应用与创建者展示字段）。
type ReleasedAppRow struct {
	core_app_release.CoreAppRelease
	ExecutionMode string `json:"execution_mode" gorm:"-"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	CreatorName   string `json:"creator_name"`
}

// GetWorkspaceRelease 返回工作空间内指定应用的当前发布记录；不存在则 ErrReleaseNotFound。
func GetWorkspaceRelease(workspaceID, appID string) (core_app_release.CoreAppRelease, error) {
	release := core_app_release.GetMulti(map[string]interface{}{
		"workspace_id": workspaceID,
		"app_id":       appID,
		"enabled":      true,
	})
	if release.ID == "" {
		return release, ErrReleaseNotFound
	}
	return release, nil
}

// ListReleasedApps 查询工作空间下已发布的应用列表（含应用名、描述、创建者名）。
func ListReleasedApps(workspaceID string) ([]ReleasedAppRow, error) {
	var rows []ReleasedAppRow
	err := database.DB.
		Model(&core_app_release.CoreAppRelease{}).
		Select("core_app_releases.*, a.name as name, a.description as description, u.name as creator_name").
		Joins("join core_apps as a on a.id = core_app_releases.app_id and a.workspace_id = core_app_releases.workspace_id").
		Joins("left join users as u on u.id = a.user_id").
		Where("core_app_releases.workspace_id = ? AND core_app_releases.enabled = ?", workspaceID, true).
		Order("core_app_releases.last_release_at desc").
		Find(&rows).Error
	for i := range rows {
		rows[i].ExecutionMode = rows[i].Mode
		if rows[i].ExecutionMode == "" {
			rows[i].ExecutionMode = core_app.AppModeWorkflow
		}
		if rows[i].Mode == core_app.AppModeHarness {
			rows[i].OverrideConfigs = nil
		}
	}
	return rows, err
}
