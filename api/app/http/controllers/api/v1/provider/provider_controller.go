package provider

import (
	"github.com/gin-gonic/gin"
	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	providerRequest "github.com/allotroper/floqex/api/app/http/requests/api/v1/provider"
	"github.com/allotroper/floqex/api/app/http/response"
	svc "github.com/allotroper/floqex/api/app/services/provider"
)

type ProviderController struct {
	controllers.BaseController
}

func (con *ProviderController) ShowPlates(c *gin.Context) {
	plates, err := svc.GetPlateFormat(c.Param("base"))
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Data(c, plates)
	return
}

func (con *ProviderController) Show(c *gin.Context) {
	request := providerRequest.GetAllProviderRequest{}
	if ok := requests.Validate(c, &request, providerRequest.GetAllProvider); !ok {
		return
	}

	ps := svc.GetWorkspaceProviders(request.WorkspaceId, request.ModelType)

	response.Data(c, ps)
}

func (con *ProviderController) Store(c *gin.Context) {
	request := providerRequest.CreateProviderRequest{}
	if ok := requests.Validate(c, &request, providerRequest.CreateProvider); !ok {
		return
	}

	p, err := svc.CreateProvider(request.WorkspaceId, request.Provider, request.Settings, request.Remark)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Created(c, p)
	return
}

func (con *ProviderController) Update(c *gin.Context) {
	request := providerRequest.UpdateProviderRequest{}
	if ok := requests.Validate(c, &request, providerRequest.UpdateProvider); !ok {
		return
	}

	p, err := svc.UpdateProvider(request.ProviderId, request.WorkspaceId, request.Provider, request.Settings, request.Remark, request.IsAvailable.Value)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Updated(c, p)
	return
}

func (con *ProviderController) Destroy(c *gin.Context) {
	request := providerRequest.DeleteProviderRequest{}
	if ok := requests.Validate(c, &request, providerRequest.DeleteProvider); !ok {
		return
	}

	err := svc.DeleteProvider(request.ProviderId, request.WorkspaceId)

	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c)
}

func (con *ProviderController) AddModel(c *gin.Context) {
	request := providerRequest.AddProviderModelRequest{}
	if ok := requests.Validate(c, &request, providerRequest.AddProviderModel); !ok {
		return
	}

	model, err := svc.AddProviderModel(request.ProviderId, request.WorkspaceId, request.Model)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Created(c, model)
}

func (con *ProviderController) UpdateModel(c *gin.Context) {
	request := providerRequest.UpdateProviderModelRequest{}
	if ok := requests.Validate(c, &request, providerRequest.UpdateProviderModel); !ok {
		return
	}

	model, err := svc.UpdateProviderModel(request.ProviderId, request.WorkspaceId, request.ModelId, request.Model, request.IsAvailable.Value)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Updated(c, model)
}

func (con *ProviderController) RemoveModel(c *gin.Context) {
	request := providerRequest.RemoveProviderModelRequest{}
	if ok := requests.Validate(c, &request, providerRequest.RemoveProviderModel); !ok {
		return
	}

	err := svc.RemoveProviderModel(request.ProviderId, request.WorkspaceId, request.ModelId)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Success(c)
}
