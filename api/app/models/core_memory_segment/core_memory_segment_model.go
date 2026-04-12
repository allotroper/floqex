package core_memory_segment

import (
	"encoding/json"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_memory_library"
	"github.com/allotroper/floqex/api/library/database"

	"gorm.io/gorm"
)

type CoreMemorySegment struct {
	models.BaseModel

	WorkspaceId string `json:"workspace_id"`
	AppId       string `json:"app_id"`
	LibraryId   string `json:"library_id"`

	Position    int    `json:"position"`
	Content     string `json:"content"`
	SegmentType string `json:"segment_type"`
	MemoryType  string `json:"memory_type"`
	IsSummary   bool   `json:"is_summary"`
	MemoryDate  string `json:"memory_date"`
	Importance  int    `json:"importance"`

	WordCount int `json:"word_count"`
	Tokens    int `json:"tokens"`

	Keywords      json.RawMessage `json:"keywords"`
	IndexNodeId   *string         `json:"index_node_id"`
	IndexNodeHash *string         `json:"index_node_hash"`

	Enable bool `json:"enable"`

	Library *core_memory_library.CoreMemoryLibrary `json:"library,omitempty" gorm:"foreignKey:LibraryId;references:ID"`

	models.CommonTimestampsField
}

func (CoreMemorySegment) TableName() string {
	return "core_memory_segments"
}

func (coreMemorySegment *CoreMemorySegment) Create() *gorm.DB {
	return database.DB.Create(&coreMemorySegment)
}

func (coreMemorySegment *CoreMemorySegment) Save() *gorm.DB {
	return database.DB.Save(&coreMemorySegment)
}

func (coreMemorySegment *CoreMemorySegment) Delete() *gorm.DB {
	return database.DB.Delete(&coreMemorySegment)
}
