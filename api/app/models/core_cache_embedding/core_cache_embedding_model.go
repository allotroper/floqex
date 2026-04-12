package core_cache_embedding

import (
	"gorm.io/gorm"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"
)

type CoreCacheEmbedding struct {
	models.BaseModel

	Model    string `json:"model"`
	Provider string `json:"provider"`

	Hash string `json:"hash"`

	Embedding string `json:"embedding"`

	models.CommonTimestampsField
}

func (coreCacheEmbedding *CoreCacheEmbedding) Create() *gorm.DB {
	return database.DB.Create(&coreCacheEmbedding)
}

func (coreCacheEmbedding *CoreCacheEmbedding) Save() *gorm.DB {
	return database.DB.Save(&coreCacheEmbedding)
}

func (coreCacheEmbedding *CoreCacheEmbedding) Delete() *gorm.DB {
	return database.DB.Delete(&coreCacheEmbedding)
}
