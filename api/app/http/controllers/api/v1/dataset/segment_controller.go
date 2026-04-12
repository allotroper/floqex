package dataset

import (
	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	datasetRequest "github.com/allotroper/floqex/api/app/http/requests/api/v1/dataset"
	"github.com/allotroper/floqex/api/app/http/response"
	svc "github.com/allotroper/floqex/api/app/services/dataset"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/gin-gonic/gin"
)

type SegmentController struct {
	controllers.BaseController
}

func (con *SegmentController) Show(c *gin.Context) {
	request := datasetRequest.GetSimplePageSegmentRequest{}
	if ok := requests.Validate(c, &request, datasetRequest.GetSimplePageSegment); !ok {
		return
	}

	ds, err := svc.GetDataset(request.DatasetId)
	if err != nil {
		response.Error(c, err)
		return
	}

	doc, err := svc.GetDocument(request.DatasetId, request.DocumentId)
	if err != nil {
		response.Error(c, err)
		return
	}

	data := map[string]interface{}{}

	segments, pager, err := svc.SimplePageSegment(c, ds, doc, data)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Data(c, map[string]interface{}{
		"segments": segments,
		"pager":    pager,
	})
	return
}

func (con *SegmentController) Store(c *gin.Context) {
	request := datasetRequest.CreateSegmentRequest{}
	if ok := requests.Validate(c, &request, datasetRequest.CreateSegment); !ok {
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

	segment, err := svc.CreateSegment(request.WorkspaceId, auth.CurrentUID(c), ds, document, request.Content, request.Keywords)
	if err != nil {
		return
	}
	response.Created(c, segment)
	return
}

func (con *SegmentController) Update(c *gin.Context) {
	request := datasetRequest.UpdateSegmentRequest{}

	if ok := requests.Validate(c, &request, datasetRequest.UpdateSegment); !ok {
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

	err := svc.ValidateDatasetSetting(ds)
	if err != nil {
		response.BadRequest(c, exceptions.ErrCoreDatasetSettingNotReady, err.Error())
		return
	}

	document, _ := svc.GetDocument(request.DatasetId, request.DocumentId)
	if document.ID == "" {
		response.Abort404(c, exceptions.ErrCoreDatasetDocumentNotFound.Error())
		return
	}

	segment, _ := svc.GetSegment(request.DocumentId, request.SegmentId)
	if segment.ID == "" {
		response.Abort404(c, exceptions.ErrCoreDatasetSegmentNotFound.Error())
		return
	}

	data := map[string]any{}
	if request.Content != nil {
		data["content"] = *request.Content
	}
	if request.Keywords != nil {
		data["keywords"] = *request.Keywords
	}
	if request.Enable != nil {
		data["enable"] = request.Enable.Value
	}

	if len(data) != 0 {
		if err := svc.UpdateSegment(segment, document, ds, data); err != nil {
			response.Error(c, err)
			return
		}
	}

	response.Success(c)
	return
}

func (con *SegmentController) Destroy(c *gin.Context) {
	request := datasetRequest.DeleteSegmentRequest{}
	if ok := requests.Validate(c, &request, datasetRequest.DeleteSegment); !ok {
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

	segment, _ := svc.GetSegment(request.DocumentId, request.SegmentId)
	if segment.ID == "" {
		response.Abort404(c, exceptions.ErrCoreDatasetSegmentNotFound.Error())
		return
	}

	err := svc.DeleteSegment(segment, document, ds)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Success(c)
	return
}
