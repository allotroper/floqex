package core_memory_segment

import (
	"fmt"

	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (coreMemorySegment CoreMemorySegment) {
	database.DB.Where("id", idstr).First(&coreMemorySegment)
	return
}

func GetBy(field, value string) (coreMemorySegment CoreMemorySegment) {
	database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&coreMemorySegment)
	return
}

func GetMulti(wheres map[string]interface{}) (coreMemorySegment CoreMemorySegment) {
	database.DB.Where(wheres).First(&coreMemorySegment)
	return
}

func All() (coreMemorySegments []CoreMemorySegment) {
	database.DB.Find(&coreMemorySegments)
	return
}

func AllMulti(wheres map[string]interface{}) (coreMemorySegments []CoreMemorySegment) {
	database.DB.Where(wheres).Find(&coreMemorySegments)
	return
}

func IsExist(field, value string) bool {
	var count int64
	database.DB.Model(CoreMemorySegment{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
	return count > 0
}

func Paginate(c *gin.Context, perPage int) (coreMemorySegments []CoreMemorySegment, paging paginator.Paging) {
	paging = paginator.Paginate(
		c,
		database.DB.Model(CoreMemorySegment{}),
		&coreMemorySegments,
		c.Request.URL.Path,
		perPage,
		false,
	)
	return
}

// AllByLibraryOrdered 某记忆库下全部分段，按 position 排序（用于拼装上下文或重索引）。
func AllByLibraryOrdered(libraryId string) (coreMemorySegments []CoreMemorySegment) {
	database.DB.Where("library_id = ?", libraryId).Order("position ASC").Find(&coreMemorySegments)
	return
}
