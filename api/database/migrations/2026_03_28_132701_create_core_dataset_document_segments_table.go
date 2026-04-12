package migrations

import (
	"database/sql"
	"encoding/json"
	"time"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type CoreDatasetDocumentSegment struct {
		models.BaseModel

		WorkspaceId string `gorm:"column:workspace_id;index;type:int8;not null"`
		UserId      string `gorm:"column:user_id;type:int8;not null"`
		DatasetId   string `gorm:"column:dataset_id;type:int8;not null;index:idx_core_dataset_document_segments_node"`
		DocumentId  string `gorm:"column:document_id;type:int8;not null;index"`
		Position    int    `gorm:"column:position;type:int;not null"`
		Content     string `gorm:"column:content;type:text;not null"`
		WordCount   int    `gorm:"column:word_count;type:int;not null"`
		Tokens      int    `gorm:"column:tokens;type:int;not null"`

		Keywords      json.RawMessage `gorm:"column:keywords;type:json;not null;default:'[]'"`
		IndexNodeId   *string         `gorm:"column:index_node_id;type:varchar(255);nullable;index:idx_core_dataset_document_segments_node"`
		IndexNodeHash *string         `gorm:"column:index_node_hash;type:varchar(255);nullable"`

		Enable bool   `gorm:"column:enable;type:bool;not null;default:true"`
		Status string `gorm:"column:status;type:varchar(255);not null;default:'waiting'"`

		RunAt  *time.Time `gorm:"column:run_at;nullable"`
		DoneAt *time.Time `gorm:"column:done_at;nullable"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&CoreDatasetDocumentSegment{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&CoreDatasetDocumentSegment{})
	}

	migrate.Add("2026_03_28_132701_create_core_dataset_document_segments_table", up, down)
}
