package core_provider_model

import (
	"fmt"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (coreProviderModel CoreProviderModel) {
	database.DB.Where("id", idstr).First(&coreProviderModel)
	return
}

func GetBy(field, value string) (coreProviderModel CoreProviderModel) {
	database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&coreProviderModel)
	return
}

func GetMulti(wheres map[string]interface{}) (coreProviderModel CoreProviderModel) {
	database.DB.Where(wheres).First(&coreProviderModel)
	return
}

func All() (coreProviderModels []CoreProviderModel) {
	database.DB.Find(&coreProviderModels)
	return
}

func IsExist(field, value string) bool {
	var count int64
	database.DB.Model(CoreProviderModel{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
	return count > 0
}

func Paginate(c *gin.Context, perPage int) (coreProviderModels []CoreProviderModel, paging paginator.Paging) {
	paging = paginator.Paginate(
		c,
		database.DB.Model(CoreProviderModel{}),
		&coreProviderModels,
		c.Request.URL.Path,
		perPage,
		false,
	)
	return
}
