package app

import (
	"context"
	"fmt"
	"time"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_memory_config"
	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/models/core_app_workflow"
	"github.com/allotroper/floqex/api/app/models/core_conversation"
	"github.com/allotroper/floqex/api/app/models/core_memory_library"
	"github.com/allotroper/floqex/api/app/models/core_memory_segment"
	"github.com/allotroper/floqex/api/app/models/core_message"
	"github.com/allotroper/floqex/api/app/models/harness"
	drafts "github.com/allotroper/floqex/api/app/models/harnessconfig"
	"github.com/allotroper/floqex/api/app/models/plaza_chat_conversation"
	"github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	"github.com/allotroper/floqex/api/app/models/user"
	"github.com/allotroper/floqex/api/app/services/harnessconfig"
	memsvc "github.com/allotroper/floqex/api/app/services/memory"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/allotroper/floqex/api/library/paginator"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func SimplePageApp(c *gin.Context, workspaceID, viewerID string, opts core_app.ListOptions) ([]core_app.ListItem, paginator.Paging, error) {
	apps, pager, err := core_app.Paginate(c, 15, workspaceID, viewerID, opts)
	if err != nil {
		return nil, pager, fmt.Errorf("load app list: %w", err)
	}
	for i := range apps {
		app := &apps[i]
		app.CreatorName = app.AuthorName
		for _, at := range []*time.Time{app.CreatedAt, app.AgentAt, app.WorkflowAt, app.LastReleaseAt} {
			if at != nil && (app.UpdatedAt == nil || at.After(*app.UpdatedAt)) {
				app.UpdatedAt = at
			}
		}
	}
	return apps, pager, nil
}

func GetApp(workspaceId string, appId string) (core_app.CoreApp, error) {
	if workspaceId == "" || appId == "" {
		return core_app.CoreApp{}, exceptions.ErrInvalidArgument
	}

	return core_app.GetMulti(map[string]interface{}{"id": appId, "workspace_id": workspaceId}), nil
}

func CreateApp(workspaceId string, user user.User, appName, appMode, appDescription, template string) (core_app.CoreApp, error) {
	app := core_app.CoreApp{
		BaseModel: models.BaseModel{
			ID: snowflake.GetStringID(),
		},
		WorkspaceId: workspaceId,
		UserId:      &user.ID,
		Name:        appName,
		Description: appDescription,
		Mode:        appMode,
	}

	if appMode == core_app.AppModeHarness {
		draft, ok := harnessconfig.NewTemplate(template)
		if !ok {
			return core_app.CoreApp{}, exceptions.ErrInvalidHarnessTemplate
		}
		draft.IncludeSteps = new(false)
		err := database.DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(&app).Error; err != nil {
				return err
			}
			return harnessconfig.Initialize(tx, harness.Scope{WorkspaceID: workspaceId, UserID: user.ID, AppID: app.ID}, draft)
		})
		if err != nil {
			return core_app.CoreApp{}, err
		}
		return app, nil
	}
	if template == "" {
		err := database.DB.Create(&app).Error
		return app, err
	}

	if appMode != core_app.AppModeWorkflow {
		return core_app.CoreApp{}, exceptions.ErrInvalidWorkflowTemplate
	}
	graph, ok := workflow.NewTemplateGraph(template)
	if !ok {
		return core_app.CoreApp{}, exceptions.ErrInvalidWorkflowTemplate
	}
	draft := core_app_workflow.CoreAppWorkflow{
		BaseModel:   models.BaseModel{ID: snowflake.GetStringID()},
		WorkspaceId: workspaceId,
		AppId:       app.ID,
		GraphData:   graph,
	}
	app.WorkflowId = &draft.ID
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&app).Error; err != nil {
			return err
		}
		return tx.Create(&draft).Error
	})
	if err != nil {
		return core_app.CoreApp{}, err
	}
	return app, nil
}

func UpdateApp(workspaceId string, appId string, appName string, appDescription string, actorID string) (core_app.CoreApp, error) {
	if workspaceId == "" || appId == "" {
		return core_app.CoreApp{}, exceptions.ErrInvalidArgument
	}

	app := core_app.GetMulti(map[string]interface{}{"id": appId, "workspace_id": workspaceId})
	if app.ID == "" || app.Mode == core_app.AppModeHarness && (app.UserId == nil || *app.UserId != actorID) {
		return core_app.CoreApp{}, exceptions.ErrAppNotFound
	}

	app.Name = appName
	app.Description = appDescription
	err := app.Save().Error
	if err != nil {
		logger.ErrorString("App", "UpdateApp", fmt.Sprintf("id: %s, args: %v, error: %v", appId, map[string]interface{}{"app_name": appName, "app_description": appDescription}, err))
		return core_app.CoreApp{}, err
	}
	return app, nil
}

func DeleteApp(workspaceId string, appId string, actorID string) error {
	if workspaceId == "" || appId == "" {
		return exceptions.ErrInvalidArgument
	}

	app := core_app.GetMulti(map[string]interface{}{"id": appId, "workspace_id": workspaceId})
	if app.ID == "" || app.Mode == core_app.AppModeHarness && (app.UserId == nil || *app.UserId != actorID) {
		return exceptions.ErrAppNotFound
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if app.Mode == core_app.AppModeHarness {
			if err := tx.Where("workspace_id = ? AND app_id = ?", workspaceId, appId).Delete(&drafts.Draft{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("workspace_id = ? AND app_id = ?", workspaceId, appId).Delete(&core_app_release.Version{}).Error; err != nil {
			return err
		}
		if err := tx.Where("workspace_id = ? AND app_id = ?", workspaceId, appId).Delete(&plaza_chat_message.PlazaChatMessage{}).Error; err != nil {
			return err
		}
		if err := tx.Where("workspace_id = ? AND app_id = ?", workspaceId, appId).Delete(&plaza_chat_conversation.PlazaChatConversation{}).Error; err != nil {
			return err
		}
		if err := tx.Where("app_id = ?", appId).Delete(&core_message.CoreMessage{}).Error; err != nil {
			return err
		}
		if err := tx.Where("app_id = ?", appId).Delete(&core_conversation.CoreConversation{}).Error; err != nil {
			return err
		}
		if err := memsvc.DeleteAppMemoryVectorCollections(context.Background(), tx, workspaceId, appId); err != nil {
			return err
		}
		if err := tx.Where("app_id = ?", appId).Delete(&core_memory_segment.CoreMemorySegment{}).Error; err != nil {
			return err
		}
		if err := tx.Where("app_id = ?", appId).Delete(&core_memory_library.CoreMemoryLibrary{}).Error; err != nil {
			return err
		}
		if err := tx.Where("app_id = ?", appId).Delete(&core_app_memory_config.CoreAppMemoryConfig{}).Error; err != nil {
			return err
		}
		if err := tx.Where("workspace_id = ? AND app_id = ?", workspaceId, appId).Delete(&core_app_release.CoreAppRelease{}).Error; err != nil {
			return err
		}
		if err := tx.Where("app_id = ?", appId).Delete(&core_app_workflow.CoreAppWorkflow{}).Error; err != nil {
			return err
		}
		if err := tx.Delete(&app).Error; err != nil {
			return err
		}
		return nil
	})

	if err != nil {
		logger.ErrorString("App", "DeleteApp", fmt.Sprintf("id: %s, error: %v", appId, err))
		return err
	}
	return nil
}
