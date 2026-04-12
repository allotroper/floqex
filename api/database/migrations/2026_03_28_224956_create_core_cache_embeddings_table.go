package migrations

import (
	"database/sql"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type CoreCacheEmbedding struct {
		models.BaseModel

		Model    string `gorm:"column:model;type:varchar(255);NOT NULL;index:idx_core_cache_embeddings_hash"`
		Provider string `gorm:"column:provider;type:varchar(255);NOT NULL;index:idx_core_cache_embeddings_hash"`

		Hash string `gorm:"column:hash;type:varchar(64);NOT NULL;index:idx_core_cache_embeddings_hash"`

		Embedding string `gorm:"column:embedding;type:bytea;NOT NULL"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&CoreCacheEmbedding{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&CoreCacheEmbedding{})
	}

	migrate.Add("2026_03_28_224956_create_core_cache_embeddings_table", up, down)
}
