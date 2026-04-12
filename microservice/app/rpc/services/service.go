package services

import (
	"google.golang.org/grpc"
	datasetServer "github.com/allotroper/floqex/microservice/app/rpc/pb/server/dataset"
	inferenceServer "github.com/allotroper/floqex/microservice/app/rpc/pb/server/inference"
	"github.com/allotroper/floqex/microservice/app/rpc/services/dataset"
	"github.com/allotroper/floqex/microservice/app/rpc/services/inference"
)

func SetupService(server *grpc.Server) {
	inferenceServer.RegisterInferenceServiceServer(server, new(inference.Service))
	datasetServer.RegisterDatasetServiceServer(server, new(dataset.Service))
}
