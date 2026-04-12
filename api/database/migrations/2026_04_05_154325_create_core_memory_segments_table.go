package migrations

import (
	"database/sql"
	"encoding/json"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type CoreMemorySegment struct {
		models.BaseModel

		WorkspaceId string `gorm:"column:workspace_id;index;type:int8;not null"`
		AppId       string `gorm:"column:app_id;type:int8;not null;index"`
		LibraryId   string `gorm:"column:library_id;type:int8;not null;index:idx_core_memory_segments_node"`

		Position    int    `gorm:"column:position;type:int;not null"`
		Content     string `gorm:"column:content;type:text;not null"`
		SegmentType string `gorm:"column:segment_type;type:varchar(32);not null;default:'';index"`
		MemoryType  string `gorm:"column:memory_type;type:varchar(32);not null;default:'short_term';index"`
		IsSummary   bool   `gorm:"column:is_summary;type:bool;not null;default:false;index"`
		MemoryDate  string `gorm:"column:memory_date;type:varchar(10);not null;default:'';index"`
		Importance  int    `gorm:"column:importance;type:int;not null;default:1;index"`

		WordCount int `gorm:"column:word_count;type:int;not null"`
		Tokens    int `gorm:"column:tokens;type:int;not null"`

		Keywords      json.RawMessage `gorm:"column:keywords;type:json;not null;default:'[]'"`
		IndexNodeId   *string         `gorm:"column:index_node_id;type:varchar(255);nullable;index:idx_core_memory_segments_node"`
		IndexNodeHash *string         `gorm:"column:index_node_hash;type:varchar(255);nullable"`

		Enable bool `gorm:"column:enable;type:bool;not null;default:true"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&CoreMemorySegment{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&CoreMemorySegment{})
	}

	migrate.Add("2026_04_05_154325_create_core_memory_segments_table", up, down)
}
