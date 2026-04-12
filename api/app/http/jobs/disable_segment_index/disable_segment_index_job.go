package disable_segment_index

import "github.com/allotroper/floqex/api/library/deepcore/store"

const DisableSegmentIndicesQueue = "indexing"

type DisableSegmentIndicesJob struct {
	SegmentId string        `json:"segment_id"`
	Segment   store.Segment `json:"segment"`
	Dataset   store.Dataset `json:"dataset"`
	IndexType string        `json:"index_type"`
}

func (j *DisableSegmentIndicesJob) Handle() {
	return
}
