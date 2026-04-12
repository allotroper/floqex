package core_dataset_document_segment

import (
	"time"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_dataset_document"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/store"

	"gorm.io/gorm"
)

type CoreDatasetDocumentSegment struct {
	models.BaseModel

	store.Segment

	Status string     `json:"status"`
	RunAt  *time.Time `json:"run_at"`
	DoneAt *time.Time `json:"done_at"`

	Document *core_dataset_document.CoreDatasetDocument `json:"document" gorm:"foreignKey:DocumentId;references:ID"`

	models.CommonTimestampsField
}

func (coreDatasetDocumentSegment *CoreDatasetDocumentSegment) Create() *gorm.DB {
	return database.DB.Create(&coreDatasetDocumentSegment)
}

func (coreDatasetDocumentSegment *CoreDatasetDocumentSegment) Save() *gorm.DB {
	return database.DB.Save(&coreDatasetDocumentSegment)
}

func (coreDatasetDocumentSegment *CoreDatasetDocumentSegment) Delete() *gorm.DB {
	return database.DB.Delete(&coreDatasetDocumentSegment)
}
