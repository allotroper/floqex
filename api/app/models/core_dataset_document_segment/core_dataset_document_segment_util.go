package core_dataset_document_segment

import (
	"fmt"
	"gorm.io/gorm"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (coreDatasetDocumentSegment CoreDatasetDocumentSegment) {
	database.DB.Where("id", idstr).First(&coreDatasetDocumentSegment)
	return
}

func GetBy(field, value string) (coreDatasetDocumentSegment CoreDatasetDocumentSegment) {
	database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&coreDatasetDocumentSegment)
	return
}

func GetMulti(wheres map[string]interface{}) (coreDatasetDocumentSegment CoreDatasetDocumentSegment) {
	database.DB.Where(wheres).First(&coreDatasetDocumentSegment)
	return
}

func All() (coreDatasetDocumentSegments []CoreDatasetDocumentSegment) {
	database.DB.Find(&coreDatasetDocumentSegments)
	return
}

func AllMulti(wheres map[string]interface{}) (coreDatasetDocumentSegments []CoreDatasetDocumentSegment) {
	database.DB.Where(wheres).Find(&coreDatasetDocumentSegments)
	return
}

func AllMultiWithDocument(wheres map[string]interface{}) (coreDatasetDocumentSegments []CoreDatasetDocumentSegment) {
	database.DB.Preload("Document").Where(wheres).Find(&coreDatasetDocumentSegments)
	return
}

func IsExist(field, value string) bool {
	var count int64
	database.DB.Model(CoreDatasetDocumentSegment{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
	return count > 0
}

func Paginate(c *gin.Context, perPage int, wheres map[string]interface{}) (coreDatasetDocumentSegments []CoreDatasetDocumentSegment, paging paginator.Paging) {
	model := database.DB.Model(&CoreDatasetDocumentSegment{})
	if datasetId, exists := wheres["dataset_id"]; exists {
		model = model.Where("dataset_id = ?", datasetId)
	}

	if documentId, exists := wheres["document_id"]; exists {
		model = model.Where("document_id = ?", documentId)
	}

	paging = paginator.Paginate(
		c,
		model.Order("position desc"),
		&coreDatasetDocumentSegments,
		c.Request.URL.Path,
		perPage,
		false,
	)
	return
}

func Update(wheres map[string]interface{}, data map[string]interface{}) *gorm.DB {
	return database.DB.Model(CoreDatasetDocumentSegment{}).Where(wheres).UpdateColumns(data)
}
