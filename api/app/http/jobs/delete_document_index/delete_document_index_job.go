package delete_document_index

import "github.com/allotroper/floqex/api/library/deepcore/store"

const DeleteDocumentIndicesQueue = "indexing"

type DeleteDocumentIndicesJob struct {
	Document store.Document `json:"document"`
	Segments []struct {
		SegmentId string        `json:"segment_id"`
		Segment   store.Segment `json:"segment"`
	} `json:"segments"`
	Dataset   store.Dataset `json:"dataset"`
	IndexType string        `json:"index_type"`
	Callback  bool          `json:"callback"`
}

func (j *DeleteDocumentIndicesJob) Handle() {
	// TODO
}
