package core_app_workflow

import (
	"fmt"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (coreAppWorkflow CoreAppWorkflow) {
	database.DB.Where("id", idstr).First(&coreAppWorkflow)
	return
}

func GetBy(field, value string) (coreAppWorkflow CoreAppWorkflow) {
	database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&coreAppWorkflow)
	return
}

func GetMulti(wheres map[string]interface{}) (coreAppWorkflow CoreAppWorkflow) {
	database.DB.Where(wheres).First(&coreAppWorkflow)
	return
}

func All() (coreAppWorkflows []CoreAppWorkflow) {
	database.DB.Find(&coreAppWorkflows)
	return
}

func IsExist(field, value string) bool {
	var count int64
	database.DB.Model(CoreAppWorkflow{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
	return count > 0
}

func Paginate(c *gin.Context, perPage int) (coreAppWorkflows []CoreAppWorkflow, paging paginator.Paging) {
	paging = paginator.Paginate(
		c,
		database.DB.Model(CoreAppWorkflow{}),
		&coreAppWorkflows,
		c.Request.URL.Path,
		perPage,
		false,
	)
	return
}

//func Default() (coreAppWorkflow CoreAppWorkflow) {
//	coreAppWorkflow := CoreAppWorkflow{
//        GraphData:
//    }
//	return
//}
