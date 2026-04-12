package core_app_release

import (
	"fmt"

	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (coreAppRelease CoreAppRelease) {
	database.DB.Where("id", idstr).First(&coreAppRelease)
	return
}

func GetBy(field, value string) (coreAppRelease CoreAppRelease) {
	database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&coreAppRelease)
	return
}

func GetMulti(wheres map[string]interface{}) (coreAppRelease CoreAppRelease) {
	database.DB.Where(wheres).First(&coreAppRelease)
	return
}

func GetByAppId(appId string) (row CoreAppRelease) {
	if appId == "" {
		return
	}
	database.DB.Where("app_id = ?", appId).First(&row)
	return
}

func All() (coreAppReleases []CoreAppRelease) {
	database.DB.Find(&coreAppReleases)
	return
}

func AllMulti(wheres map[string]interface{}) (coreAppReleases []CoreAppRelease) {
	database.DB.Where(wheres).Find(&coreAppReleases)
	return
}

func IsExist(field, value string) bool {
	var count int64
	database.DB.Model(CoreAppRelease{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
	return count > 0
}

func Paginate(c *gin.Context, perPage int) (coreAppReleases []CoreAppRelease, paging paginator.Paging) {
	paging = paginator.Paginate(
		c,
		database.DB.Model(CoreAppRelease{}),
		&coreAppReleases,
		c.Request.URL.Path,
		perPage,
		false,
	)
	return
}
