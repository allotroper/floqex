package dataset

import (
	"context"
	"encoding/json"
	"fmt"

	datasetpb "github.com/allotroper/floqex/api/app/rpc/pb/client/dataset"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/grpc"
)

func DeleteSegmentNodes(ctx context.Context, ds store.Dataset, nodeIDs []string) error {
	if ds.Collection.Name == "" {
		return fmt.Errorf("dataset collection name is empty")
	}
	if len(nodeIDs) == 0 {
		return nil
	}

	client := datasetpb.NewDatasetServiceClient(grpc.Connection)
	dsRaw, _ := json.Marshal(ds)
	_, err := client.DeleteSegmentNodes(ctx, &datasetpb.DeleteSegmentNodesRequest{
		Dataset: string(dsRaw),
		NodeIds: nodeIDs,
	})
	return err
}
