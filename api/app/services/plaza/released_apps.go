package plaza

import (
	"encoding/json"

	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/app/services/workflowruntime"
	"github.com/allotroper/floqex/api/library/database"
)

// ReleasedAppRow 广场应用列表单行（发布记录 + 应用与创建者展示字段）。
type ReleasedAppRow struct {
	FileLimits        *attachments.FileLimits  `json:"file_limits,omitempty" gorm:"-"`
	AcceptsFiles      bool                     `json:"accepts_files,omitempty" gorm:"-"`
	ChatImagesEnabled bool                     `json:"chat_images_enabled" gorm:"-"`
	ImageLimits       *attachments.ImageLimits `json:"image_limits,omitempty" gorm:"-"`
	AcceptsDocuments  bool                     `json:"accepts_documents,omitempty" gorm:"-"`
	AcceptsImages     bool                     `json:"accepts_images,omitempty" gorm:"-"`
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
	if err != nil {
		return nil, err
	}
	enabled := attachments.Enabled(database.DB, workspaceID)
	var fileLimits *attachments.FileLimits
	if enabled && len(rows) > 0 {
		fileLimits = attachments.LimitsForFiles(database.DB)
	}
	var versions []string
	for i := range rows {
		rows[i].ChatImagesEnabled = enabled
		rows[i].ExecutionMode = rows[i].Mode
		if rows[i].ExecutionMode == "" {
			rows[i].ExecutionMode = core_app.AppModeWorkflow
		}
		if rows[i].Mode == core_app.AppModeHarness {
			rows[i].OverrideConfigs = nil
			if enabled && rows[i].VersionID != nil {
				versions = append(versions, *rows[i].VersionID)
			}
		} else if enabled && rows[i].OverrideConfigs != nil {
			if start, e := workflowruntime.PublishedStart(*rows[i].OverrideConfigs); e == nil {
				rows[i].AcceptsImages = start.AcceptsImages
				rows[i].AcceptsDocuments = fileLimits != nil && start.AcceptsDocuments
				rows[i].AcceptsFiles = fileLimits != nil && start.AcceptsFiles
			}
		}
	}
	if len(versions) > 0 {
		var records []core_app_release.Version
		if err := database.DB.Select("id,app_id,snapshot").Where("workspace_id=? AND mode=? AND id IN ?", workspaceID, core_app.AppModeHarness, versions).Find(&records).Error; err != nil {
			return nil, err
		}
		type capabilities struct{ images, files bool }
		available := map[[2]string]capabilities{}
		for _, v := range records {
			var c harnessconfig.Config
			if json.Unmarshal([]byte(v.Snapshot), &c) == nil {
				available[[2]string{v.AppID, v.ID}] = capabilities{c.AcceptsImages(), c.AcceptsFiles()}
			}
		}
		for i, r := range rows {
			if r.Mode == core_app.AppModeHarness && r.VersionID != nil {
				allowed := available[[2]string{r.AppId, *r.VersionID}]
				rows[i].AcceptsImages, rows[i].AcceptsFiles = allowed.images, fileLimits != nil && allowed.files
				rows[i].AcceptsDocuments = rows[i].AcceptsFiles
			}
		}
	}
	for i := range rows {
		if rows[i].AcceptsFiles || rows[i].AcceptsImages {
			rows[i].FileLimits = fileLimits
		}
		if rows[i].AcceptsImages {
			rows[i].ImageLimits = attachments.Limits()
		}
	}
	return rows, nil
}
