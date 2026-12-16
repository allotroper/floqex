package app

import (
	"math"

	"github.com/allotroper/floqex/api/app/models/core_memory_segment"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/paginator"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"gorm.io/gorm"
)

const maxMemorySegmentsPerPage = 50

// ListAppMemoryLibrarySegments returns one page of core_memory_segments for the library.
func ListAppMemoryLibrarySegments(c *gin.Context, workspaceId, appId, libraryId, userId string) ([]core_memory_segment.CoreMemorySegment, paginator.Paging, error) {
	if _, err := GetAppMemoryLibrary(workspaceId, appId, libraryId, userId); err != nil {
		return nil, paginator.Paging{}, err
	}

	page := cast.ToInt(c.Query(config.Get("paging.url_query_page")))
	if page <= 0 {
		page = 1
	}
	perPage := cast.ToInt(c.Query(config.Get("paging.url_query_per_page")))
	if perPage <= 0 {
		perPage = config.GetInt("paging.per_page")
	}
	if perPage > maxMemorySegmentsPerPage {
		perPage = maxMemorySegmentsPerPage
	}

	scope := func(db *gorm.DB) *gorm.DB {
		return db.Where(
			"workspace_id = ? AND app_id = ? AND library_id = ?",
			workspaceId, appId, libraryId,
		)
	}

	var total int64
	if err := database.DB.Model(&core_memory_segment.CoreMemorySegment{}).Scopes(scope).Count(&total).Error; err != nil {
		return nil, paginator.Paging{}, err
	}

	totalPage := int(math.Ceil(float64(total) / float64(perPage)))
	if totalPage < 1 {
		totalPage = 1
	}
	if page > totalPage {
		page = totalPage
	}
	offset := (page - 1) * perPage

	var rows []core_memory_segment.CoreMemorySegment
	if err := database.DB.Model(&core_memory_segment.CoreMemorySegment{}).
		Scopes(scope).
		Order("position DESC, id DESC").
		Limit(perPage).
		Offset(offset).
		Find(&rows).Error; err != nil {
		return nil, paginator.Paging{}, err
	}

	return rows, paginator.Paging{
		CurrentPage: page,
		PerPage:     perPage,
		TotalPage:   totalPage,
		TotalCount:  total,
	}, nil
}
