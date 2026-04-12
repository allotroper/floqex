package upload_storage

import (
	"fmt"
    "github.com/allotroper/floqex/api/library/database"
    "github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (uploadStorage UploadStorage) {
    database.DB.Where("id", idstr).First(&uploadStorage)
    return
}

func GetBy(field, value string) (uploadStorage UploadStorage) {
    database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&uploadStorage)
    return
}

func GetMulti(wheres map[string]interface{}) (uploadStorage UploadStorage) {
	database.DB.Where(wheres).First(&uploadStorage)
	return
}

func All() (uploadStorages []UploadStorage) {
    database.DB.Find(&uploadStorages)
    return
}

func IsExist(field, value string) bool {
    var count int64
    database.DB.Model(UploadStorage{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
    return count > 0
}

func Paginate(c *gin.Context, perPage int) (uploadStorages []UploadStorage, paging paginator.Paging) {
    paging = paginator.Paginate(
        c,
        database.DB.Model(UploadStorage{}),
        &uploadStorages,
        c.Request.URL.Path,
        perPage,
        false,
    )
    return
}