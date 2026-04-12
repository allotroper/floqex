package plaza_chat_conversation

import (
	"fmt"
    "github.com/allotroper/floqex/api/library/database"
    "github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (plazaChatConversation PlazaChatConversation) {
    database.DB.Where("id", idstr).First(&plazaChatConversation)
    return
}

func GetBy(field, value string) (plazaChatConversation PlazaChatConversation) {
    database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&plazaChatConversation)
    return
}

func GetMulti(wheres map[string]interface{}) (plazaChatConversation PlazaChatConversation) {
	database.DB.Where(wheres).First(&plazaChatConversation)
	return
}

func All() (plazaChatConversations []PlazaChatConversation) {
    database.DB.Find(&plazaChatConversations)
    return
}

func AllMulti(wheres map[string]interface{}) (plazaChatConversations []PlazaChatConversation) {
	database.DB.Where(wheres).Find(&plazaChatConversations)
	return
}

func IsExist(field, value string) bool {
    var count int64
    database.DB.Model(PlazaChatConversation{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
    return count > 0
}

func Paginate(c *gin.Context, perPage int) (plazaChatConversations []PlazaChatConversation, paging paginator.Paging) {
    paging = paginator.Paginate(
        c,
        database.DB.Model(PlazaChatConversation{}),
        &plazaChatConversations,
        c.Request.URL.Path,
        perPage,
        false,
    )
    return
}