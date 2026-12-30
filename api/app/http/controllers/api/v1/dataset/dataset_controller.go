package dataset

import (
	"encoding/json"
	"strings"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	datasetRequest "github.com/allotroper/floqex/api/app/http/requests/api/v1/dataset"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	svc "github.com/allotroper/floqex/api/app/services/dataset"
	providerSvc "github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
	"github.com/gin-gonic/gin"
)

type DatasetController struct {
	controllers.BaseController
}

func (con *DatasetController) Show(c *gin.Context) {
	request := datasetRequest.GetSimplePageDatasetRequest{}
	if ok := requests.Validate(c, &request, datasetRequest.GetSimplePageDataset); !ok {
		return
	}

	opts := core_dataset.ListOptions{
		Search: strings.TrimSpace(c.DefaultQuery("q", c.DefaultQuery("name", request.Name))),
		Status: c.Query("status"), Sort: c.Query("sort"),
	}
	if opts.Status != "" && opts.Status != "ready" && opts.Status != "unready" {
		response.ValidationError(c, map[string][]string{"status": {"知识库状态无效"}})
		return
	}
	if opts.Sort != "" && opts.Sort != "created_at" && opts.Sort != "updated_at" {
		response.ValidationError(c, map[string][]string{"sort": {"排序方式无效"}})
		return
	}

	dataset, p, err := svc.SimplePageDataset(c, request.WorkspaceId, opts)
	if err != nil {
		response.Abort500(c, "加载知识库列表失败，请稍后重试")
		return
	}

	response.Data(c, map[string]interface{}{
		"datasets": dataset,
		"pager":    p,
	})
	return
}

func (con *DatasetController) ShowProcessRule(c *gin.Context) {
	dataset, err := svc.GetDataset(c.Param("dataset_id"))
	if err != nil {
		response.Error(c, err)
		return
	}

	if dataset.ID == "" || dataset.WorkspaceId != c.Param("workspace_id") {
		response.Abort404(c)
		return
	}
	if dataset.DatasetType == "image" {
		response.Data(c, gin.H{"dataset": dataset, "process_rule": nil})
		return
	}
	processRules, err := svc.GetDatasetProcessRule(dataset)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Data(c, map[string]interface{}{
		"dataset":      dataset,
		"process_rule": processRules,
	})
}

func (con *DatasetController) UpdateProcessRule(c *gin.Context) {
	request := datasetRequest.UpdateProcessRuleRequest{}
	if ok := requests.Validate(c, &request, datasetRequest.UpdateProcessRule); !ok {
		return
	}

	dataset, err := svc.GetDataset(request.DatasetId)
	if err != nil {
		response.Error(c, err)
		return
	}

	if dataset.ID == "" || dataset.WorkspaceId != request.WorkspaceId {
		response.Abort404(c)
		return
	}
	var processRule knowledge.ProcessRule
	err = json.Unmarshal(request.ProcessRule, &processRule)
	if err != nil {
		response.Error(c, exceptions.ErrInvalidArgument, exceptions.ErrInvalidArgument.Error())
		return
	}

	err = svc.UpdateDatasetProcessRule(dataset, processRule)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Success(c)
}

func (con *DatasetController) CustomStore(c *gin.Context) {
	request := datasetRequest.CreateCustomDatasetRequest{}
	if ok := requests.Validate(c, &request, datasetRequest.CreateCustomDataset); !ok {
		return
	}
	var processRule knowledge.ProcessRule
	err := json.Unmarshal([]byte(request.ProcessRule), &processRule)
	if err != nil {
		response.Error(c, exceptions.ErrInvalidArgument, exceptions.ErrInvalidArgument.Error())
		return
	}

	var retrievalMethod knowledge.RetrievalMethod
	rmBytes := request.RetrievalMethod
	rmBytes, err = normalizeRetrievalModelIDs(request.WorkspaceId, rmBytes)
	if err != nil {
		response.Error(c, err)
		return
	}
	err = json.Unmarshal(rmBytes, &retrievalMethod)
	if err != nil {
		response.Error(c, exceptions.ErrInvalidArgument, exceptions.ErrInvalidArgument.Error())
		return
	}

	providerName, embeddingModelName, err := providerSvc.ResolveWorkspaceProviderModel(
		request.WorkspaceId,
		request.ProviderId,
		request.ProviderModelId,
		constant.TextEmbedding,
	)
	if err != nil {
		response.Error(c, err)
		return
	}

	dataset, document, err := svc.InitDatasetWithDocument(c.Request.Context(), request.WorkspaceId, auth.CurrentUID(c),
		request.SourceType, request.SourceId,
		request.IndexingMethod,
		providerName,
		embeddingModelName,
		processRule, retrievalMethod)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Data(c, gin.H{
		"dataset":  dataset,
		"document": document,
	})
}

func (con *DatasetController) DefaultStore(c *gin.Context) {

}

func (con *DatasetController) Update(c *gin.Context) {
	request := datasetRequest.UpdateRetrievalMethodRequest{}
	if ok := requests.Validate(c, &request, datasetRequest.UpdateRetrievalMethod); !ok {
		return
	}

	dataset, err := svc.GetDataset(request.DatasetId)
	if err != nil {
		response.Error(c, err)
		return
	}

	if dataset.ID == "" || dataset.WorkspaceId != c.Param("workspace_id") {
		response.Abort404(c)
		return
	}

	retrievalMethod := knowledge.RetrievalMethod{}
	rmBytes, err := normalizeRetrievalModelIDs(dataset.WorkspaceId, request.RetrievalMethod)
	if err != nil {
		response.Error(c, err)
		return
	}
	err = json.Unmarshal(rmBytes, &retrievalMethod)
	if err != nil {
		response.Error(c, err)
		return
	}

	providerName, embeddingModelName, err := providerSvc.ResolveWorkspaceProviderModel(
		dataset.WorkspaceId,
		request.ProviderId,
		request.ProviderModelId,
		constant.TextEmbedding,
	)
	if err != nil {
		response.Error(c, err)
		return
	}

	err = svc.UpdateRetrievalMethod(dataset, retrievalMethod, request.IndexingMethod, providerName, embeddingModelName)
	if err != nil {
		response.Error(c, err)
		return
	}

	err = svc.UpdateInformation(dataset, request.Name, request.Description)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c)
	return
}

func normalizeRetrievalModelIDs(workspaceId string, raw json.RawMessage) (json.RawMessage, error) {
	return svc.NormalizeRetrievalMethodRaw(workspaceId, raw)
}

func (con *DatasetController) Destroy(c *gin.Context) {
	request := datasetRequest.DeleteDatasetRequest{}
	if ok := requests.Validate(c, &request, datasetRequest.DeleteDataset); !ok {
		return
	}

	dataset, err := svc.GetDataset(request.DatasetId)

	if err != nil {
		response.Error(c, err)
		return
	}

	if dataset.ID == "" || dataset.WorkspaceId != c.Param("workspace_id") {
		response.Abort404(c)
		return
	}
	err = svc.DeleteDataset(dataset)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Success(c)
	return
}

func (con *DatasetController) IndexPreview(c *gin.Context) {
	request := datasetRequest.IndexPreviewRequest{}
	if ok := requests.Validate(c, &request, datasetRequest.IndexPreview); !ok {
		return
	}
	var processRule knowledge.ProcessRule
	err := json.Unmarshal([]byte(request.ProcessRule), &processRule)
	if err != nil {
		response.Error(c, exceptions.ErrInvalidArgument, exceptions.ErrInvalidArgument.Error())
		return
	}

	result, err := svc.IndexingPreview(c.Request.Context(), request.WorkspaceId, auth.CurrentUID(c),
		request.StorageType, request.StorageId, processRule, request.IndexingMethod)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Data(c, result)
}

func (con *DatasetController) HitTesting(c *gin.Context) {
	request := datasetRequest.HitTestingRequest{}
	if ok := requests.Validate(c, &request, datasetRequest.HitTesting); !ok {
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

	var retrievalMethod knowledge.RetrievalMethod
	rmBytes, err := normalizeRetrievalModelIDs(request.WorkspaceId, request.RetrievalMethod)
	if err != nil {
		response.Error(c, err)
		return
	}
	_ = json.Unmarshal(rmBytes, &retrievalMethod)

	docs, err := svc.HitTesting(ds, request.Query, retrievalMethod)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Data(c, docs)
	return
}
