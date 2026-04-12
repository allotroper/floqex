package core_conversation

import (
	"fmt"
    "github.com/allotroper/floqex/api/library/database"
    "github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (coreConversation CoreConversation) {
    database.DB.Where("id", idstr).First(&coreConversation)
    return
}

func GetBy(field, value string) (coreConversation CoreConversation) {
    database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&coreConversation)
    return
}

func GetMulti(wheres map[string]interface{}) (coreConversation CoreConversation) {
	database.DB.Where(wheres).First(&coreConversation)
	return
}

func All() (coreConversations []CoreConversation) {
    database.DB.Find(&coreConversations)
    return
}

func IsExist(field, value string) bool {
    var count int64
    database.DB.Model(CoreConversation{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
    return count > 0
}

func Paginate(c *gin.Context, perPage int) (coreConversations []CoreConversation, paging paginator.Paging) {
    paging = paginator.Paginate(
        c,
        database.DB.Model(CoreConversation{}),
        &coreConversations,
        c.Request.URL.Path,
        perPage,
        false,
    )
    return
}