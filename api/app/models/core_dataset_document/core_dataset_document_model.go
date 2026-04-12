package core_dataset_document

import (
	"encoding/json"
	"time"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"
)

type CoreDatasetDocument struct {
	models.BaseModel

	WorkspaceId string          `json:"workspace_id"`
	UserId      string          `json:"user_id"`
	DatasetId   string          `json:"dataset_id"`
	Position    int             `json:"position"`
	Name        string          `json:"name"`
	SourceType  string          `json:"source_type"`
	SourceInfo  json.RawMessage `json:"source_info"`
	StorageId   *string         `json:"storage_id"`

	ProcessRuleId string     `json:"process_rule_id"`
	Batch         string     `json:"batch"`
	ProcessRunAt  *time.Time `json:"process_run_at"`
	ProcessDoneAt *time.Time `json:"process_done_at"`

	WordCount *int `json:"word_count"`

	Tokens          *int     `json:"tokens"`
	IndexingLatency *float64 `json:"indexing_latency"`

	IndexStatus string `json:"index_status"`
	Enable      bool   `json:"enable"`

	models.CommonTimestampsField
}

func (coreDatasetDocument *CoreDatasetDocument) Create() {
	database.DB.Create(&coreDatasetDocument)
}

func (coreDatasetDocument *CoreDatasetDocument) Save() (rowsAffected int64) {
	result := database.DB.Save(&coreDatasetDocument)
	return result.RowsAffected
}

func (coreDatasetDocument *CoreDatasetDocument) Delete() (rowsAffected int64) {
	result := database.DB.Delete(&coreDatasetDocument)
	return result.RowsAffected
}
