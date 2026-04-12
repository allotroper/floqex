package core_cache_embedding

import (
	"fmt"
    "github.com/allotroper/floqex/api/library/database"
    "github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
)

func Get(idstr string) (coreCacheEmbedding CoreCacheEmbedding) {
    database.DB.Where("id", idstr).First(&coreCacheEmbedding)
    return
}

func GetBy(field, value string) (coreCacheEmbedding CoreCacheEmbedding) {
    database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&coreCacheEmbedding)
    return
}

func GetMulti(wheres map[string]interface{}) (coreCacheEmbedding CoreCacheEmbedding) {
	database.DB.Where(wheres).First(&coreCacheEmbedding)
	return
}

func All() (coreCacheEmbeddings []CoreCacheEmbedding) {
    database.DB.Find(&coreCacheEmbeddings)
    return
}

func IsExist(field, value string) bool {
    var count int64
    database.DB.Model(CoreCacheEmbedding{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
    return count > 0
}

func Paginate(c *gin.Context, perPage int) (coreCacheEmbeddings []CoreCacheEmbedding, paging paginator.Paging) {
    paging = paginator.Paginate(
        c,
        database.DB.Model(CoreCacheEmbedding{}),
        &coreCacheEmbeddings,
        c.Request.URL.Path,
        perPage,
        false,
    )
    return
}