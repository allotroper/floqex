package core_message

import (
	"fmt"
    "github.com/allotroper/floqex/api/library/database"
    "github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (coreMessage CoreMessage) {
    database.DB.Where("id", idstr).First(&coreMessage)
    return
}

func GetBy(field, value string) (coreMessage CoreMessage) {
    database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&coreMessage)
    return
}

func GetMulti(wheres map[string]interface{}) (coreMessage CoreMessage) {
	database.DB.Where(wheres).First(&coreMessage)
	return
}

func All() (coreMessages []CoreMessage) {
    database.DB.Find(&coreMessages)
    return
}

func IsExist(field, value string) bool {
    var count int64
    database.DB.Model(CoreMessage{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
    return count > 0
}

func Paginate(c *gin.Context, perPage int) (coreMessages []CoreMessage, paging paginator.Paging) {
    paging = paginator.Paginate(
        c,
        database.DB.Model(CoreMessage{}),
        &coreMessages,
        c.Request.URL.Path,
        perPage,
        false,
    )
    return
}