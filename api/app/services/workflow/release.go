package workflow

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/models/core_app_workflow"
)

func PublishAppWorkflow(app core_app.CoreApp) (core_app_release.CoreAppRelease, error) {
	if app.ID == "" {
		return core_app_release.CoreAppRelease{}, exceptions.ErrAppNotFound
	}

	appWorkflow, err := GetAppWorkflow(app)
	if err != nil {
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
	release := core_app_release.GetMulti(map[string]interface{}{
		"workspace_id": app.WorkspaceId,
		"app_id":       app.ID,
	})
	if release.ID == "" {
		release = core_app_release.CoreAppRelease{
			WorkspaceId:     app.WorkspaceId,
			AppId:           app.ID,
			Mode:            app.Mode,
			OverrideConfigs: &overrideConfigs,
			LastReleaseAt:   &now,
		}
		if err := release.Create().Error; err != nil {
			return core_app_release.CoreAppRelease{}, err
		}
		return release, nil
	}

	release.Mode = app.Mode
	release.OverrideConfigs = &overrideConfigs
	release.LastReleaseAt = &now
	if err := release.Save().Error; err != nil {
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
