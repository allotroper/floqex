package core_dataset

import (
	"fmt"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (coreDataset CoreDataset) {
	database.DB.Where("id", idstr).First(&coreDataset)
	return
}

func GetBy(field, value string) (coreDataset CoreDataset) {
	database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&coreDataset)
	return
}

func GetMulti(wheres map[string]interface{}) (coreDataset CoreDataset) {
	database.DB.Where(wheres).First(&coreDataset)
	return
}

func All() (coreDatasets []CoreDataset) {
	database.DB.Find(&coreDatasets)
	return
}

func IsExist(field, value string) bool {
	var count int64
	database.DB.Model(CoreDataset{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
	return count > 0
}

func Paginate(c *gin.Context, perPage int, wheres map[string]interface{}) (coreDatasets []CoreDataset, paging paginator.Paging) {
	model := database.DB.Model(CoreDataset{}).Where(wheres)

	if name, exist := wheres["name"]; exist {
		model = model.Where("name like ?", "%"+name.(string)+"%")
	}

	if workspaceId, exist := wheres["workspace_id"]; exist {
		model = model.Where("workspace_id = ?", workspaceId)
	}

	paging = paginator.Paginate(
		c,
		model.Order("created_at desc"),
		&coreDatasets,
		c.Request.URL.Path,
		perPage,
		false,
	)
	return
}
