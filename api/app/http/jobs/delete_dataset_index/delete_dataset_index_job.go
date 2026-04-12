package delete_dataset_index

import "github.com/allotroper/floqex/api/library/deepcore/store"

const DeleteDatasetIndicesQueue = "indexing"

type DeleteDatasetIndicesJob struct {
	Dataset store.Dataset
}

func (j *DeleteDatasetIndicesJob) Handle() {
	return
}
