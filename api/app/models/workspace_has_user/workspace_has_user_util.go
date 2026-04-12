package workspace_has_user

import (
	"fmt"
    "github.com/allotroper/floqex/api/library/database"
    "github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (workspaceHasUser WorkspaceHasUser) {
    database.DB.Where("id", idstr).First(&workspaceHasUser)
    return
}

func GetBy(field, value string) (workspaceHasUser WorkspaceHasUser) {
    database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&workspaceHasUser)
    return
}

func GetMulti(wheres map[string]interface{}) (workspaceHasUser WorkspaceHasUser) {
	database.DB.Where(wheres).First(&workspaceHasUser)
	return
}

func All() (workspaceHasUsers []WorkspaceHasUser) {
    database.DB.Find(&workspaceHasUsers)
    return
}

func IsExist(field, value string) bool {
    var count int64
    database.DB.Model(WorkspaceHasUser{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
    return count > 0
}

func Paginate(c *gin.Context, perPage int) (workspaceHasUsers []WorkspaceHasUser, paging paginator.Paging) {
    paging = paginator.Paginate(
        c,
        database.DB.Model(WorkspaceHasUser{}),
        &workspaceHasUsers,
        c.Request.URL.Path,
        perPage,
        false,
    )
    return
}

func ListByWorkspace(workspaceId string) (workspaceHasUsers []WorkspaceHasUser) {
	database.DB.Where("workspace_id = ?", workspaceId).Order("created_at ASC").Find(&workspaceHasUsers)
	return
}