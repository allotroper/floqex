package listen_document_indexing

import (
	"github.com/allotroper/floqex/api/library/deepcore/store"
)

const ListenDocumentIndexingJobQueue = "indexing"

type ListenDocumentIndexingJob struct {
	Document    store.Document `json:"document"`
	Dataset     store.Dataset  `json:"dataset"`
	WorkSpaceId string         `json:"workspace_id"`
	UserId      string         `json:"user_id"`
}

func (j *ListenDocumentIndexingJob) Handle() {
	return
}
