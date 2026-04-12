package core_memory_library

import (
	"fmt"
	"strings"

	"github.com/allotroper/floqex/api/library/database"
	deepmemory "github.com/allotroper/floqex/api/library/deepcore/memory"
	"github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (coreMemoryLibrary CoreMemoryLibrary) {
	database.DB.Where("id", idstr).First(&coreMemoryLibrary)
	return
}

func GetBy(field, value string) (coreMemoryLibrary CoreMemoryLibrary) {
	database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&coreMemoryLibrary)
	return
}

func GetMulti(wheres map[string]interface{}) (coreMemoryLibrary CoreMemoryLibrary) {
	database.DB.Where(wheres).First(&coreMemoryLibrary)
	return
}

func All() (coreMemoryLibraries []CoreMemoryLibrary) {
	database.DB.Find(&coreMemoryLibraries)
	return
}

func AllMulti(wheres map[string]interface{}) (coreMemoryLibraries []CoreMemoryLibrary) {
	database.DB.Where(wheres).Find(&coreMemoryLibraries)
	return
}

func ListByApp(workspaceId, appId string) ([]CoreMemoryLibrary, error) {
	var libs []CoreMemoryLibrary
	err := database.DB.Where("workspace_id = ? AND app_id = ?", workspaceId, appId).
		Order("scope ASC, source_type ASC, source_id ASC, updated_at DESC").
		Find(&libs).Error
	return libs, err
}

func IsExist(field, value string) bool {
	var count int64
	database.DB.Model(CoreMemoryLibrary{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
	return count > 0
}

func Paginate(c *gin.Context, perPage int) (coreMemoryLibraries []CoreMemoryLibrary, paging paginator.Paging) {
	paging = paginator.Paginate(
		c,
		database.DB.Model(CoreMemoryLibrary{}),
		&coreMemoryLibraries,
		c.Request.URL.Path,
		perPage,
		false,
	)
	return
}

func GetByScopeSource(workspaceId, appId, scope, sourceType, sourceId string) (coreMemoryLibrary CoreMemoryLibrary) {
	scope = strings.TrimSpace(scope)
	if scope == "" || scope == deepmemory.ScopeMemory {
		database.DB.Where(
			"workspace_id = ? AND app_id = ? AND scope = ? AND source_type = ? AND source_id = ?",
			workspaceId, appId, deepmemory.ScopeMemory, sourceType, sourceId,
		).First(&coreMemoryLibrary)
		if coreMemoryLibrary.ID != "" {
			return
		}
		database.DB.Where(
			"workspace_id = ? AND app_id = ? AND scope IN ? AND source_type = ? AND source_id = ?",
			workspaceId, appId, []string{deepmemory.LegacyScopeShortTerm, deepmemory.LegacyScopeLongTerm}, sourceType, sourceId,
		).Order("updated_at DESC").First(&coreMemoryLibrary)
		return
	}
	database.DB.Where(
		"workspace_id = ? AND app_id = ? AND scope = ? AND source_type = ? AND source_id = ?",
		workspaceId, appId, scope, sourceType, sourceId,
	).First(&coreMemoryLibrary)
	return
}
