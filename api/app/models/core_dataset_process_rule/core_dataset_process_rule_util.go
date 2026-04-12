package core_dataset_process_rule

import (
	"fmt"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (coreDatasetProcessRule CoreDatasetProcessRule) {
	database.DB.Where("id", idstr).First(&coreDatasetProcessRule)
	return
}

func GetBy(field, value string) (coreDatasetProcessRule CoreDatasetProcessRule) {
	database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&coreDatasetProcessRule)
	return
}

func GetMulti(wheres map[string]interface{}) (coreDatasetProcessRule CoreDatasetProcessRule) {
	database.DB.Where(wheres).First(&coreDatasetProcessRule)
	return
}

func All() (coreDatasetProcessRules []CoreDatasetProcessRule) {
	database.DB.Find(&coreDatasetProcessRules)
	return
}

func IsExist(field, value string) bool {
	var count int64
	database.DB.Model(CoreDatasetProcessRule{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
	return count > 0
}

func Paginate(c *gin.Context, perPage int) (coreDatasetProcessRules []CoreDatasetProcessRule, paging paginator.Paging) {
	paging = paginator.Paginate(
		c,
		database.DB.Model(CoreDatasetProcessRule{}),
		&coreDatasetProcessRules,
		c.Request.URL.Path,
		perPage,
		false,
	)
	return
}
