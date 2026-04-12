package core_provider

import (
	"fmt"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (coreProvider CoreProvider) {
	database.DB.Where("id", idstr).First(&coreProvider)
	return
}

func GetBy(field, value string) (coreProvider CoreProvider) {
	database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&coreProvider)
	return
}

func GetMulti(wheres map[string]interface{}) (coreProvider CoreProvider) {
	database.DB.Where(wheres).First(&coreProvider)
	return
}

func All() (coreProviders []CoreProvider) {
	database.DB.Find(&coreProviders)
	return
}

func AllMulti(wheres map[string]interface{}) (coreProviders []CoreProvider) {
	database.DB.Where(wheres).Find(&coreProviders)
	return
}

func AllMultiWithModels(wheres map[string]interface{}) (coreProviders []CoreProvider) {
	database.DB.Where(wheres).Preload("Models").Find(&coreProviders)
	return
}

func IsExist(field, value string) bool {
	var count int64
	database.DB.Model(CoreProvider{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
	return count > 0
}

func Paginate(c *gin.Context, perPage int) (coreProviders []CoreProvider, paging paginator.Paging) {
	paging = paginator.Paginate(
		c,
		database.DB.Model(CoreProvider{}),
		&coreProviders,
		c.Request.URL.Path,
		perPage,
		false,
	)
	return
}
