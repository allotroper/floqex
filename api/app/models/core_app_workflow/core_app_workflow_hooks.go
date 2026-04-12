package core_app_workflow

import (
	"encoding/json"
	"gorm.io/gorm"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
)

func (coreAppWorkflow *CoreAppWorkflow) BeforeSave(tx *gorm.DB) (err error) {
	err = coreAppWorkflow.BaseModel.BeforeSave(tx)
	if err != nil {
		return err
	}

	if coreAppWorkflow.GraphData != nil {
		coreAppWorkflow.GraphData.StripForPersistence()
	}
	graphData, _ := json.Marshal(coreAppWorkflow.GraphData)
	coreAppWorkflow.Graph = (*json.RawMessage)(&graphData)
	return nil
}

func (coreAppWorkflow *CoreAppWorkflow) BeforeCreate(tx *gorm.DB) (err error) {
	err = coreAppWorkflow.BaseModel.BeforeCreate(tx)
	if err != nil {
		return err
	}

	if coreAppWorkflow.GraphData != nil {
		coreAppWorkflow.GraphData.StripForPersistence()
	}
	graphData, _ := json.Marshal(coreAppWorkflow.GraphData)
	coreAppWorkflow.Graph = (*json.RawMessage)(&graphData)
	return nil
}

// func (coreAppWorkflow *CoreAppWorkflow) AfterCreate(tx *gorm.DB) (err error) {}
// func (coreAppWorkflow *CoreAppWorkflow) BeforeUpdate(tx *gorm.DB) (err error) {}
// func (coreAppWorkflow *CoreAppWorkflow) AfterUpdate(tx *gorm.DB) (err error) {}
// func (coreAppWorkflow *CoreAppWorkflow) AfterSave(tx *gorm.DB) (err error) {}
// func (coreAppWorkflow *CoreAppWorkflow) BeforeDelete(tx *gorm.DB) (err error) {}
// func (coreAppWorkflow *CoreAppWorkflow) AfterDelete(tx *gorm.DB) (err error) {}

func (coreAppWorkflow *CoreAppWorkflow) AfterFind(tx *gorm.DB) error {
	if coreAppWorkflow.Graph == nil || len(*coreAppWorkflow.Graph) == 0 {
		return nil
	}
	var g workflow.Graph
	if err := json.Unmarshal(*coreAppWorkflow.Graph, &g); err != nil {
		return err
	}
	g.HydratePresentationIcons()
	coreAppWorkflow.GraphData = &g
	return nil
}

func (coreAppWorkflow *CoreAppWorkflow) AfterCreate(tx *gorm.DB) error {
	if coreAppWorkflow.GraphData != nil {
		coreAppWorkflow.GraphData.HydratePresentationIcons()
	}
	return nil
}

func (coreAppWorkflow *CoreAppWorkflow) AfterSave(tx *gorm.DB) error {
	if coreAppWorkflow.GraphData != nil {
		coreAppWorkflow.GraphData.HydratePresentationIcons()
	}
	return nil
}
