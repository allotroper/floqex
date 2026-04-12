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

	type CoreDatasetDocument struct {
		models.BaseModel

		WorkspaceId string          `gorm:"column:workspace_id;index;type:int8;not null"`
		UserId      string          `gorm:"column:user_id;type:int8;not null"`
		DatasetId   string          `gorm:"column:dataset_id;type:int8;not null"`
		Position    int             `gorm:"column:position;type:int;not null"`
		Name        string          `gorm:"column:name;type:varchar(255);not null"`
		SourceType  string          `gorm:"column:source_type;type:varchar(255);not null"`
		SourceInfo  json.RawMessage `gorm:"column:source_info;type:json;not null;default:'{}'"`
		StorageId   *string         `gorm:"column:storage_id;type:int8;nullable"`

		WordCount *int `gorm:"column:word_count;type:int;nullable"`

		ProcessRuleId string     `gorm:"column:process_rule_id;type:int8;not null"`
		Batch         string     `gorm:"column:batch;type:varchar(255);not null"`
		ProcessRunAt  *time.Time `gorm:"column:process_run_at;nullable"`
		ProcessDoneAt *time.Time `gorm:"column:process_done_at;nullable"`

		Tokens          *int     `gorm:"column:tokens;type:int;nullable"`
		IndexingLatency *float64 `gorm:"column:indexing_latency;type:float8;nullable"`

		IndexStatus string `gorm:"column:index_status;type:varchar(255);not null;default:'waiting'"`
		Enable      bool   `gorm:"column:enable;type:bool;not null;default=true"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&CoreDatasetDocument{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&CoreDatasetDocument{})
	}

	migrate.Add("2026_03_28_084529_create_core_dataset_documents_table", up, down)
}
