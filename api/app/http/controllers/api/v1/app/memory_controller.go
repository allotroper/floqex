package app

import (
	"strings"

	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	appRequest "github.com/allotroper/floqex/api/app/http/requests/api/v1/app"
	"github.com/allotroper/floqex/api/app/http/response"
	appService "github.com/allotroper/floqex/api/app/services/app"
	"github.com/allotroper/floqex/api/library/auth"

	"github.com/gin-gonic/gin"
)

type MemoryController struct {
	controllers.BaseController
}

// UpdateEmbeddingModel PUT .../memories/embedding-model
func (con *MemoryController) UpdateEmbeddingModel(c *gin.Context) {
	req := appRequest.UpdateAppMemoryEmbeddingRequest{}
	if ok := requests.Validate(c, &req, appRequest.UpdateAppMemoryEmbedding); !ok {
		return
	}

	cfg, err := appService.UpsertAppMemoryEmbeddingConfig(
		req.WorkspaceId,
		req.AppId,
		req.EmbeddingProviderId,
		req.EmbeddingProviderModelId,
	)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Updated(c, cfg)
}

// ShowConfig GET .../memories/config
func (con *MemoryController) ShowConfig(c *gin.Context) {
	req := appRequest.GetAppMemoryConfigRequest{}
	if ok := requests.Validate(c, &req, appRequest.GetAppMemoryConfig); !ok {
		return
	}

	cfg, err := appService.GetAppMemoryConfig(req.WorkspaceId, req.AppId)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Data(c, cfg)
}

func (con *MemoryController) ListLibraries(c *gin.Context) {
	req := appRequest.ListAppMemoryLibrariesRequest{}
	if ok := requests.Validate(c, &req, appRequest.ListAppMemoryLibraries); !ok {
		return
	}

	libs, paging, err := appService.ListAppMemoryLibraries(
		c,
		req.WorkspaceId,
		req.AppId,
		strings.TrimSpace(req.SourceId),
		auth.CurrentUID(c),
	)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Data(c, map[string]interface{}{
		"libraries": libs,
		"pager":     paging,
	})
}

// ShowLibrary GET .../memories/libraries/:library_id
func (con *MemoryController) ShowLibrary(c *gin.Context) {
	req := appRequest.GetAppMemoryLibraryRequest{}
	if ok := requests.Validate(c, &req, appRequest.GetAppMemoryLibrary); !ok {
		return
	}

	lib, err := appService.GetAppMemoryLibrary(req.WorkspaceId, req.AppId, req.LibraryId, auth.CurrentUID(c))
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Data(c, lib)
}

// ListLibrarySegments GET .../memories/libraries/:library_id/segments
func (con *MemoryController) ListLibrarySegments(c *gin.Context) {
	req := appRequest.ListAppMemoryLibrarySegmentsRequest{}
	if ok := requests.Validate(c, &req, appRequest.ListAppMemoryLibrarySegments); !ok {
		return
	}

	rows, paging, err := appService.ListAppMemoryLibrarySegments(c, req.WorkspaceId, req.AppId, req.LibraryId, auth.CurrentUID(c))
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Data(c, map[string]interface{}{
		"segments": rows,
		"pager":    paging,
	})
}

// StoreLibrarySegment POST .../memories/libraries/:library_id/segments
func (con *MemoryController) StoreLibrarySegment(c *gin.Context) {
	req := appRequest.CreateAppMemoryLibrarySegmentRequest{}
	if ok := requests.Validate(c, &req, appRequest.CreateAppMemoryLibrarySegment); !ok {
		return
	}

	seg, err := appService.CreateAppMemoryLibrarySegment(
		req.WorkspaceId,
		req.AppId,
		req.LibraryId,
		auth.CurrentUID(c),
		req.SegmentType,
		req.MemoryType,
		req.Content,
		req.Keywords,
	)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Created(c, seg)
}

// UpdateLibrarySegment PUT .../memories/libraries/:library_id/segments/:segment_id
func (con *MemoryController) UpdateLibrarySegment(c *gin.Context) {
	req := appRequest.UpdateAppMemoryLibrarySegmentRequest{}
	if ok := requests.Validate(c, &req, appRequest.UpdateAppMemoryLibrarySegment); !ok {
		return
	}

	err := appService.UpdateAppMemoryLibrarySegment(
		req.WorkspaceId,
		req.AppId,
		req.LibraryId,
		auth.CurrentUID(c),
		req.SegmentId,
		req.Content,
		req.Keywords,
	)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Success(c)
}

// DestroyLibrarySegment DELETE .../memories/libraries/:library_id/segments/:segment_id
func (con *MemoryController) DestroyLibrarySegment(c *gin.Context) {
	req := appRequest.DeleteAppMemoryLibrarySegmentRequest{}
	if ok := requests.Validate(c, &req, appRequest.DeleteAppMemoryLibrarySegment); !ok {
		return
	}

	err := appService.DeleteAppMemoryLibrarySegment(
		req.WorkspaceId,
		req.AppId,
		req.LibraryId,
		auth.CurrentUID(c),
		req.SegmentId,
	)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Success(c)
}
