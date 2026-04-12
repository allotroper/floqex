package delete_dataset_index

import (
	"fmt"
	"github.com/allotroper/floqex/microservice/library/timezone"
	"github.com/allotroper/floqex/microservice/library/deepcore/store"
	"github.com/allotroper/floqex/microservice/library/deepcore/vector"
	"github.com/allotroper/floqex/microservice/library/grpc"
	"github.com/allotroper/floqex/microservice/library/logger"
)

const DeleteDatasetIndicesQueue = "indexing"

type DeleteDatasetIndicesJob struct {
	Dataset store.Dataset
}

func (j *DeleteDatasetIndicesJob) Handle() {
	logger.InfoString("DeleteDatasetIndicesJob", "Handle Start", fmt.Sprintf("Dataset ID : %s", j.Dataset.ID))
	runAt := timezone.Now()

	if j.Dataset.IndexingMethod == store.IndexingMethodExpensive {
		v := vector.New(j.Dataset, grpc.Connection)
		err := v.Delete()
		if err != nil {
			logger.ErrorString("DeleteDatasetIndicesJob", "Handle", fmt.Sprintf("Delete Error: %v", err))
			return
		}
	}

	endAt := timezone.Now()
	logger.InfoString("DeleteDatasetIndicesJob", "Handle", fmt.Sprintf("Processed dataset: %s, latency: %s", j.Dataset.ID, endAt.Sub(runAt)))
}
