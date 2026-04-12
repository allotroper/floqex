package core_dataset_collection

import (
	"fmt"

	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/paginator"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (coreDatasetCollection CoreDatasetCollection) {
	database.DB.Where("id", idstr).First(&coreDatasetCollection)
	return
}

func GetBy(field, value string) (coreDatasetCollection CoreDatasetCollection) {
	database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&coreDatasetCollection)
	return
}

func GetMulti(wheres map[string]interface{}) (coreDatasetCollection CoreDatasetCollection) {
	database.DB.Where(wheres).First(&coreDatasetCollection)
	return
}

func All() (coreDatasetCollections []CoreDatasetCollection) {
	database.DB.Find(&coreDatasetCollections)
	return
}

func IsExist(field, value string) bool {
	var count int64
	database.DB.Model(CoreDatasetCollection{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
	return count > 0
}

func Paginate(c *gin.Context, perPage int) (coreDatasetCollections []CoreDatasetCollection, paging paginator.Paging) {
	paging = paginator.Paginate(
		c,
		database.DB.Model(CoreDatasetCollection{}),
		&coreDatasetCollections,
		c.Request.URL.Path,
		perPage,
		false,
	)
	return
}

func GenerateCollectionName(datasetId string) string {
	return cases.Title(language.Und).String(fmt.Sprintf("%s%s", store.CollectionNodePrefix, datasetId))
}
