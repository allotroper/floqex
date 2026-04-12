package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type CoreMemoryLibrary struct {
		models.BaseModel

		WorkspaceId    string `gorm:"column:workspace_id;type:int8;not null;index;uniqueIndex:idx_core_memory_libraries_scope_source"`
		AppId          string `gorm:"column:app_id;type:int8;not null;index;uniqueIndex:idx_core_memory_libraries_scope_source"`
		Scope          string `gorm:"column:scope;type:varchar(32);not null;uniqueIndex:idx_core_memory_libraries_scope_source"`
		SourceType     string `gorm:"column:source_type;type:varchar(32);not null;default:'user';uniqueIndex:idx_core_memory_libraries_scope_source"`
		SourceId       string `gorm:"column:source_id;type:int8;not null;uniqueIndex:idx_core_memory_libraries_scope_source"`
		CollectionName string `gorm:"column:collection_name;type:varchar(128);not null;default:'';index"`

		Enable bool `gorm:"column:enable;type:bool;not null;default:true"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&CoreMemoryLibrary{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&CoreMemoryLibrary{})
	}

	migrate.Add("2026_04_05_152851_create_core_memory_libraries_table", up, down)
}
