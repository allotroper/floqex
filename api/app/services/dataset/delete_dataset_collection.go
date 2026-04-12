package dataset

import (
	"context"
	"encoding/json"
	"fmt"

	datasetpb "github.com/allotroper/floqex/api/app/rpc/pb/client/dataset"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/grpc"
)

func DeleteDatasetCollection(ctx context.Context, ds store.Dataset) error {
	if ds.Collection.Name == "" && ds.ID == "" {
		return fmt.Errorf("dataset collection name and id are empty")
	}

	client := datasetpb.NewDatasetServiceClient(grpc.Connection)
	dsRaw, err := json.Marshal(ds)
	if err != nil {
		return err
	}
	_, err = client.DeleteDatasetCollection(ctx, &datasetpb.DeleteDatasetCollectionRequest{
		Dataset: string(dsRaw),
	})
	return err
}
