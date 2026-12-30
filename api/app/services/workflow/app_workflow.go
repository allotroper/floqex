package workflow

import (
	"encoding/json"
	"errors"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_workflow"
	datasetSvc "github.com/allotroper/floqex/api/app/services/dataset"
	"github.com/allotroper/floqex/api/library/database"
	libWorkflow "github.com/allotroper/floqex/api/library/deepcore/workflow"
	kbNode "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/knowledge_base"
	memoryReadNode "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/memory_read"
	"github.com/allotroper/floqex/api/library/logger"

	"gorm.io/gorm"
)

func GetAppWorkflow(app core_app.CoreApp) (core_app_workflow.CoreAppWorkflow, error) {
	if app.ID == "" || app.Mode == core_app.AppModeHarness {
		return core_app_workflow.CoreAppWorkflow{}, exceptions.ErrAppNotFound
	}

	appWorkflow := core_app_workflow.GetMulti(map[string]interface{}{"app_id": app.ID, "workspace_id": app.WorkspaceId})

	if appWorkflow.ID == "" {
		defaultWorkflowGraph := libWorkflow.GetDefaultWorkflowGraph()
		err := database.DB.Transaction(func(tx *gorm.DB) error {
			// 空白工作流延迟到首次打开时才建图，初始化不算一次编辑。
			appWorkflow = core_app_workflow.CoreAppWorkflow{
				AppId:                 app.ID,
				WorkspaceId:           app.WorkspaceId,
				GraphData:             &defaultWorkflowGraph,
				CommonTimestampsField: app.CommonTimestampsField,
			}

			if err := tx.Create(&appWorkflow).Error; err != nil {
				return err
			}

			result := tx.Model(&app).Where("workspace_id = ?", app.WorkspaceId).UpdateColumn("workflow_id", appWorkflow.ID)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return exceptions.ErrAppNotFound
			}
			return nil
		})

		if err != nil {
			logger.ErrorString("GetAppWorkflow", "init workflow", err.Error())
			return core_app_workflow.CoreAppWorkflow{}, err
		}
	}

	return appWorkflow, nil
}

func SaveAppWorkflow(app core_app.CoreApp, userID string, graphRaw json.RawMessage) (core_app_workflow.CoreAppWorkflow, error) {
	if app.ID == "" || app.Mode == core_app.AppModeHarness {
		return core_app_workflow.CoreAppWorkflow{}, exceptions.ErrAppNotFound
	}

	var graph libWorkflow.Graph
	if err := json.Unmarshal(graphRaw, &graph); err != nil {
		return core_app_workflow.CoreAppWorkflow{}, errors.New("画板数据格式错误")
	}
	if err := graph.ValidateReturnFields(); err != nil {
		return core_app_workflow.CoreAppWorkflow{}, err
	}
	if err := graph.ValidateAttachmentSources(); err != nil {
		return core_app_workflow.CoreAppWorkflow{}, err
	}
	if err := graph.ValidateAttachmentSourcePaths(); err != nil {
		return core_app_workflow.CoreAppWorkflow{}, err
	}
	if err := graph.PrepareSkills(database.DB, app.WorkspaceId, userID); err != nil {
		return core_app_workflow.CoreAppWorkflow{}, err
	}
	for _, n := range graph.Nodes {
		kn, ok := n.(*kbNode.Node)
		if ok && kn.SearchesImages() {
			ds, err := datasetSvc.GetDataset(kn.DatabaseID)
			if err != nil || ds.ID == "" || ds.WorkspaceId != app.WorkspaceId || ds.DatasetType != "image" {
				return core_app_workflow.CoreAppWorkflow{}, errors.New("图片知识库不存在")
			}
			continue
		}
		if ok && kn.RetrievalMethod != nil {
			normalized, err := datasetSvc.NormalizeRetrievalMethodStruct(app.WorkspaceId, kn.RetrievalMethod)
			if err != nil {
				return core_app_workflow.CoreAppWorkflow{}, err
			}
			kn.RetrievalMethod = normalized
			continue
		}
		mrn, ok := n.(*memoryReadNode.Node)
		if ok && mrn.RetrievalMethod != nil {
			normalized, err := datasetSvc.NormalizeRetrievalMethodStruct(app.WorkspaceId, mrn.RetrievalMethod)
			if err != nil {
				return core_app_workflow.CoreAppWorkflow{}, err
			}
			mrn.RetrievalMethod = normalized
		}
	}

	appWorkflow := core_app_workflow.GetMulti(map[string]interface{}{
		"app_id":       app.ID,
		"workspace_id": app.WorkspaceId,
	})

	if appWorkflow.ID == "" {
		appWorkflow = core_app_workflow.CoreAppWorkflow{
			AppId:       app.ID,
			WorkspaceId: app.WorkspaceId,
			GraphData:   &graph,
		}
		if err := database.DB.Create(&appWorkflow).Error; err != nil {
			return core_app_workflow.CoreAppWorkflow{}, err
		}
	} else {
		appWorkflow.GraphData = &graph
		if err := database.DB.Save(&appWorkflow).Error; err != nil {
			return core_app_workflow.CoreAppWorkflow{}, err
		}
	}

	return appWorkflow, nil
}
