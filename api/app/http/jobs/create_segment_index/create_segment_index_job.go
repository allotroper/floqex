package create_segment_index

import (
	"github.com/allotroper/floqex/api/library/deepcore/store"
)

const CreateSegmentIndicesQueue = "indexing"

type CreateSegmentIndicesJob struct {
	Document  store.Document `json:"document"`
	Dataset   store.Dataset  `json:"dataset"`
	SegmentId string         `json:"segment_id"`
	Segment   store.Segment  `json:"segment"`
	UserId    string         `json:"user_id"`
}

func (j *CreateSegmentIndicesJob) Handle() {
	return
}
