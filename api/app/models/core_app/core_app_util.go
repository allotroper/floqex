package core_app

import (
	"fmt"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (coreApp CoreApp) {
	database.DB.Where("id", idstr).First(&coreApp)
	return
}

func GetBy(field, value string) (coreApp CoreApp) {
	database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&coreApp)
	return
}

func GetMulti(wheres map[string]interface{}) (coreApp CoreApp) {
	database.DB.Where(wheres).First(&coreApp)
	return
}

func All() (coreApps []CoreApp) {
	database.DB.Find(&coreApps)
	return
}

func IsExist(field, value string) bool {
	var count int64
	database.DB.Model(CoreApp{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
	return count > 0
}

func Paginate(c *gin.Context, perPage int, workspaceId string) (coreApps []CoreApp, paging paginator.Paging) {
	paging = paginator.Paginate(
		c,
		database.DB.Model(CoreApp{}).
			Where("workspace_id = ?", workspaceId),
		&coreApps,
		c.Request.URL.Path,
		perPage,
		false,
	)
	return
}
