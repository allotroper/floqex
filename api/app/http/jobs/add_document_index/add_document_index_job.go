package add_document_index

import "github.com/allotroper/floqex/api/library/deepcore/store"

const AddDocumentIndicesQueue = "indexing"

type AddDocumentIndicesJob struct {
	Document store.Document `json:"document"`
	Dataset  store.Dataset  `json:"dataset"`
	Segments []struct {
		SegmentId string        `json:"segment_id"`
		Segment   store.Segment `json:"segment"`
	} `json:"segments"`
	UserId    string `json:"user_id"`
	IndexType string `json:"index_type"`
}

func (j *AddDocumentIndicesJob) Handle() {
	// TODO
}
