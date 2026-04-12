package plaza_chat_message

import (
	"fmt"
    "github.com/allotroper/floqex/api/library/database"
    "github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (plazaChatMessage PlazaChatMessage) {
    database.DB.Where("id", idstr).First(&plazaChatMessage)
    return
}

func GetBy(field, value string) (plazaChatMessage PlazaChatMessage) {
    database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&plazaChatMessage)
    return
}

func GetMulti(wheres map[string]interface{}) (plazaChatMessage PlazaChatMessage) {
	database.DB.Where(wheres).First(&plazaChatMessage)
	return
}

func All() (plazaChatMessages []PlazaChatMessage) {
    database.DB.Find(&plazaChatMessages)
    return
}

func AllMulti(wheres map[string]interface{}) (plazaChatMessages []PlazaChatMessage) {
	database.DB.Where(wheres).Find(&plazaChatMessages)
	return
}

func IsExist(field, value string) bool {
    var count int64
    database.DB.Model(PlazaChatMessage{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
    return count > 0
}

func Paginate(c *gin.Context, perPage int) (plazaChatMessages []PlazaChatMessage, paging paginator.Paging) {
    paging = paginator.Paginate(
        c,
        database.DB.Model(PlazaChatMessage{}),
        &plazaChatMessages,
        c.Request.URL.Path,
        perPage,
        false,
    )
    return
}