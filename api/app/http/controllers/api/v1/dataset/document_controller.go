package dataset

import (
	"github.com/gin-gonic/gin"
	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	datasetRequest "github.com/allotroper/floqex/api/app/http/requests/api/v1/dataset"
	"github.com/allotroper/floqex/api/app/http/response"
	svc "github.com/allotroper/floqex/api/app/services/dataset"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/deepcore/store"
)

type DocumentController struct {
	controllers.BaseController
}

func (con *DocumentController) Show(c *gin.Context) {
	request := datasetRequest.GetSimplePageDocumentRequest{}
	if ok := requests.Validate(c, &request, datasetRequest.GetSimplePageDocument); !ok {
		return
	}

	data := map[string]interface{}{}
	if request.Name != "" {
		data["name"] = request.Name
	}

	ds, err := svc.GetDataset(request.DatasetId)
	if err != nil {
		response.Error(c, err)
		return
	}

	documents, pager, err := svc.SimplePageDocument(c, ds, data)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Data(c, map[string]interface{}{
		"documents": documents,
		"pager":     pager,
	})
	return
}

func (con *DocumentController) Store(c *gin.Context) {
	request := datasetRequest.CreateDocumentRequest{}
	if ok := requests.Validate(c, &request, datasetRequest.CreateDocument); !ok {
		return
	}

	ds, _ := svc.GetDataset(request.DatasetId)
	if ds.ID == "" {
		response.Abort404(c, exceptions.ErrCoreDatasetNotFound.Error())
		return
	}

	if ds.WorkspaceId != request.WorkspaceId {
		response.Abort404(c, exceptions.ErrCoreDatasetNotFound.Error())
		return
	}

	if err := svc.ValidateDatasetSetting(ds); err != nil {
		response.Error(c, err)
		return
	}

	processRule, _ := svc.GetDatasetProcessRule(ds)
	if processRule.ID == "" {
		response.Abort404(c, exceptions.ErrCoreDatasetProcessRuleNotFound.Error())
		return
	}

	document, err := svc.CreateDocument(request.WorkspaceId, auth.CurrentUID(c),
		ds, request.SourceType, request.SourceId,
		ds.IndexingMethod, *ds.Model,
		store.ProcessRule{
			ID:   request.DatasetId,
			Rule: processRule.ProcessRule,
		},
		*ds.RetrievalMethodStruct)
	if err != nil {
		return
	}

	response.Created(c, document)
	return
}

func (con *DocumentController) UpdateName(c *gin.Context) {
	request := datasetRequest.UpdateDocumentNameRequest{}

	if ok := requests.Validate(c, &request, datasetRequest.UpdateDocumentName); !ok {
		return
	}

	ds, _ := svc.GetDataset(request.DatasetId)
	if ds.ID == "" {
		response.Abort404(c, exceptions.ErrCoreDatasetNotFound.Error())
		return
	}

	if ds.WorkspaceId != request.WorkspaceId {
		response.Abort404(c, exceptions.ErrCoreDatasetNotFound.Error())
		return
	}

	document, _ := svc.GetDocument(request.DatasetId, request.DocumentId)
	if document.ID == "" {
		response.Abort404(c, exceptions.ErrCoreDatasetDocumentNotFound.Error())
		return
	}

	err := svc.UpdateDocumentName(document, ds, request.Name)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Success(c)
	return
}

func (con *DocumentController) UpdateStatus(c *gin.Context) {
	request := datasetRequest.UpdateDocumentStatusRequest{}

	if ok := requests.Validate(c, &request, datasetRequest.UpdateDocumentStatus); !ok {
		return
	}

	ds, _ := svc.GetDataset(request.DatasetId)
	if ds.ID == "" {
		response.Abort404(c, exceptions.ErrCoreDatasetNotFound.Error())
		return
	}
	if ds.WorkspaceId != request.WorkspaceId {
		response.Abort404(c, exceptions.ErrCoreDatasetNotFound.Error())
		return
	}
	document, _ := svc.GetDocument(request.DatasetId, request.DocumentId)
	if document.ID == "" {
		response.Abort404(c, exceptions.ErrCoreDatasetDocumentNotFound.Error())
	}

	err := svc.UpdateDocumentStatus(document, ds, request.Enable.Value)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Success(c)
	return
}

func (con *DocumentController) Destroy(c *gin.Context) {
	request := datasetRequest.DeleteDocumentRequest{}
	if ok := requests.Validate(c, &request, datasetRequest.DeleteDocument); !ok {
		return
	}

	ds, _ := svc.GetDataset(request.DatasetId)
	if ds.ID == "" {
		response.Abort404(c, exceptions.ErrCoreDatasetNotFound.Error())
		return
	}
	if ds.WorkspaceId != request.WorkspaceId {
		response.Abort404(c, exceptions.ErrCoreDatasetNotFound.Error())
		return
	}

	document, _ := svc.GetDocument(request.DatasetId, request.DocumentId)
	if document.ID == "" {
		response.Abort404(c, exceptions.ErrCoreDatasetDocumentNotFound.Error())
		return
	}

	err := svc.DeleteDocument(document, ds)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c)
	return
}
