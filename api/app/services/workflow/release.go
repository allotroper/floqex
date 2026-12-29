package workflow

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/models/core_app_workflow"
	"github.com/allotroper/floqex/api/app/services/workflowruntime"
	"github.com/allotroper/floqex/api/library/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

func PublishAppWorkflow(app core_app.CoreApp, userID string) (core_app_release.CoreAppRelease, error) {
	if app.ID == "" {
		return core_app_release.CoreAppRelease{}, exceptions.ErrAppNotFound
	}

	appWorkflow, err := GetAppWorkflow(app)
	if err != nil {
		return core_app_release.CoreAppRelease{}, err
	}

	if appWorkflow.GraphData == nil {
		return core_app_release.CoreAppRelease{}, errors.New("workflow graph is empty")
	}
	if err := appWorkflow.GraphData.ValidateReturnFields(); err != nil {
		return core_app_release.CoreAppRelease{}, err
	}
	if err := appWorkflow.GraphData.ValidateAttachmentSourcePaths(); err != nil {
		return core_app_release.CoreAppRelease{}, err
	}
	graphRaw, err := workflowGraphRaw(appWorkflow)
	if err != nil {
		return core_app_release.CoreAppRelease{}, err
	}

	overrideConfigsData, err := json.Marshal(map[string]any{
		"workflow": map[string]any{
			"workflow_id": appWorkflow.ID,
			"type":        appWorkflow.Type,
			"graph":       graphRaw,
		},
	})
	if err != nil {
		return core_app_release.CoreAppRelease{}, err
	}
	overrideConfigs := json.RawMessage(overrideConfigsData)

	now := time.Now()
	var release core_app_release.CoreAppRelease
	err = database.DB.Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		var current core_app.CoreApp
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id=? AND workspace_id=? AND mode=?", app.ID, app.WorkspaceId, core_app.AppModeWorkflow).Take(&current).Error; err != nil {
			return err
		}
		if err := workflowruntime.BindImages(tx, appWorkflow.GraphData, app.WorkspaceId, nil); err != nil {
			return err
		}
		if err := workflowruntime.BindFiles(appWorkflow.GraphData, nil); err != nil {
			return err
		}
		if err := appWorkflow.GraphData.PrepareSkills(tx, app.WorkspaceId, userID); err != nil {
			return err
		}
		version := core_app_release.Version{WorkspaceID: app.WorkspaceId, AppID: app.ID, Mode: core_app.AppModeWorkflow, Snapshot: string(overrideConfigs)}
		if err := tx.Create(&version).Error; err != nil {
			return err
		}
		err := tx.Where("workspace_id=? AND app_id=?", app.WorkspaceId, app.ID).Take(&release).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		release.WorkspaceId, release.AppId, release.Mode = app.WorkspaceId, app.ID, app.Mode
		release.OverrideConfigs, release.VersionID, release.LastReleaseAt = &overrideConfigs, &version.ID, &now
		if release.ID == "" {
			return tx.Create(&release).Error
		}
		return tx.Save(&release).Error
	})
	if err != nil {
		return core_app_release.CoreAppRelease{}, err
	}
	return release, nil
}

func workflowGraphRaw(appWorkflow core_app_workflow.CoreAppWorkflow) (json.RawMessage, error) {
	if appWorkflow.Graph != nil && len(*appWorkflow.Graph) > 0 {
		return append(json.RawMessage{}, (*appWorkflow.Graph)...), nil
	}
	if appWorkflow.GraphData == nil {
		return nil, errors.New("workflow graph is empty")
	}
	raw, err := json.Marshal(appWorkflow.GraphData)
	if err != nil {
		return nil, err
	}
	return raw, nil
}
