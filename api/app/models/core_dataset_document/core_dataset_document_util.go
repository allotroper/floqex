package core_dataset_document

import (
	"fmt"

	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (coreDatasetDocument CoreDatasetDocument) {
	database.DB.Where("id", idstr).First(&coreDatasetDocument)
	return
}

func GetBy(field, value string) (coreDatasetDocument CoreDatasetDocument) {
	database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&coreDatasetDocument)
	return
}

func GetLastPositionBy(field, value string) (coreDatasetDocument CoreDatasetDocument) {
	database.DB.Where(fmt.Sprintf("%s = ?", field), value).Order("position DESC").Find(&coreDatasetDocument)
	return
}

func GetMulti(wheres map[string]interface{}) (coreDatasetDocument CoreDatasetDocument) {
	database.DB.Where(wheres).First(&coreDatasetDocument)
	return
}

func All() (coreDatasetDocuments []CoreDatasetDocument) {
	database.DB.Find(&coreDatasetDocuments)
	return
}

func IsExist(field, value string) bool {
	var count int64
	database.DB.Model(CoreDatasetDocument{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
	return count > 0
}

func CountByDatasetIDs(datasetIDs []string) map[string]int64 {
	if len(datasetIDs) == 0 {
		return map[string]int64{}
	}
	type aggRow struct {
		DatasetID string `gorm:"column:dataset_id"`
		Cnt       int64  `gorm:"column:cnt"`
	}
	var rows []aggRow
	database.DB.Model(&CoreDatasetDocument{}).
		Select("dataset_id, COUNT(*) AS cnt").
		Where("dataset_id IN ?", datasetIDs).
		Group("dataset_id").
		Scan(&rows)
	out := make(map[string]int64, len(rows))
	for _, r := range rows {
		out[r.DatasetID] = r.Cnt
	}
	return out
}

func Paginate(c *gin.Context, perPage int, wheres map[string]interface{}) (coreDatasetDocuments []CoreDatasetDocument, paging paginator.Paging) {
	model := database.DB.Model(&CoreDatasetDocument{})
	if name, exists := wheres["name"]; exists {
		model = model.Where("name like ?", "%"+name.(string)+"%")
	}

	if datasetId, exists := wheres["dataset_id"]; exists {
		model = model.Where("dataset_id = ?", datasetId)
	}

	paging = paginator.Paginate(
		c,
		model.Order("created_at desc"),
		&coreDatasetDocuments,
		c.Request.URL.Path,
		perPage,
		false,
	)
	return
}
