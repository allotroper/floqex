package app

import (
	"errors"
	"math"
	"strings"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models/core_memory_library"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/database"
	deepmemory "github.com/allotroper/floqex/api/library/deepcore/memory"
	"github.com/allotroper/floqex/api/library/paginator"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"gorm.io/gorm"
)

const maxMemoryLibrariesPerPage = 50

// 普通记忆库沿用应用权限，个人记忆库只允许所属用户访问。
func visibleMemoryLibraries(db *gorm.DB, workspaceId, appId, userId string) *gorm.DB {
	q := db.Where("workspace_id = ? AND app_id = ?", workspaceId, appId)
	if strings.TrimSpace(userId) == "" {
		return q.Where("scope NOT LIKE ?", deepmemory.UserScopePrefix+"%")
	}
	return q.Where("(scope NOT LIKE ? OR scope = ?)", deepmemory.UserScopePrefix+"%", deepmemory.UserScope(userId))
}

func GetAppMemoryLibrary(workspaceId, appId, libraryId, userId string) (core_memory_library.CoreMemoryLibrary, error) {
	appRow, err := GetApp(workspaceId, appId)
	if err != nil {
		return core_memory_library.CoreMemoryLibrary{}, err
	}
	if appRow.ID == "" {
		return core_memory_library.CoreMemoryLibrary{}, exceptions.ErrAppNotFound
	}
	var lib core_memory_library.CoreMemoryLibrary
	err = visibleMemoryLibraries(database.DB, workspaceId, appId, userId).Where("id = ?", libraryId).First(&lib).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return core_memory_library.CoreMemoryLibrary{}, exceptions.ErrMemoryLibraryNotFound
	}
	if err != nil {
		return core_memory_library.CoreMemoryLibrary{}, exceptions.ErrUnexcepted
	}
	return lib, nil
}

// ListAppMemoryLibraries returns one page of memory libraries for the app.
// sourceId 非空时按来源 ID **精确**匹配；分页参数取自 query（page、per_page）。
func ListAppMemoryLibraries(c *gin.Context, workspaceId, appId, sourceId, userId string) ([]core_memory_library.CoreMemoryLibrary, paginator.Paging, error) {
	appRow, err := GetApp(workspaceId, appId)
	if err != nil {
		return nil, paginator.Paging{}, err
	}
	if appRow.ID == "" {
		return nil, paginator.Paging{}, exceptions.ErrAppNotFound
	}

	sourceId = strings.TrimSpace(sourceId)

	page := cast.ToInt(c.Query(config.Get("paging.url_query_page")))
	if page <= 0 {
		page = 1
	}
	perPage := cast.ToInt(c.Query(config.Get("paging.url_query_per_page")))
	if perPage <= 0 {
		perPage = config.GetInt("paging.per_page")
	}
	if perPage > maxMemoryLibrariesPerPage {
		perPage = maxMemoryLibrariesPerPage
	}

	scope := func(db *gorm.DB) *gorm.DB {
		q := visibleMemoryLibraries(db, workspaceId, appId, userId)
		if sourceId != "" {
			q = q.Where("source_id = ?", sourceId)
		}
		return q
	}

	var total int64
	if err := database.DB.Model(&core_memory_library.CoreMemoryLibrary{}).Scopes(scope).Count(&total).Error; err != nil {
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

	var libs []core_memory_library.CoreMemoryLibrary
	if err := database.DB.Model(&core_memory_library.CoreMemoryLibrary{}).
		Scopes(scope).
		Order("scope ASC, source_type ASC, source_id ASC, updated_at DESC").
		Limit(perPage).
		Offset(offset).
		Find(&libs).Error; err != nil {
		return nil, paginator.Paging{}, err
	}

	return libs, paginator.Paging{
		CurrentPage: page,
		PerPage:     perPage,
		TotalPage:   totalPage,
		TotalCount:  total,
	}, nil
}
