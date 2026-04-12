package workspace

import (
	"fmt"
    "github.com/allotroper/floqex/api/library/database"
    "github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (workspace Workspace) {
    database.DB.Where("id", idstr).First(&workspace)
    return
}

func GetBy(field, value string) (workspace Workspace) {
    database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&workspace)
    return
}

func GetMulti(wheres map[string]interface{}) (workspace Workspace) {
	database.DB.Where(wheres).First(&workspace)
	return
}

func All() (workspaces []Workspace) {
    database.DB.Find(&workspaces)
    return
}

func IsExist(field, value string) bool {
    var count int64
    database.DB.Model(Workspace{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
    return count > 0
}

func Paginate(c *gin.Context, perPage int) (workspaces []Workspace, paging paginator.Paging) {
    paging = paginator.Paginate(
        c,
        database.DB.Model(Workspace{}),
        &workspaces,
        c.Request.URL.Path,
        perPage,
        false,
    )
    return
}