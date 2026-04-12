package grpc

import (
	"google.golang.org/grpc"

	"github.com/allotroper/floqex/microservice/config"
	"github.com/allotroper/floqex/microservice/library/logger"
)

var Connection *grpc.ClientConn

const RecvStopTag = "RecvStop"

func SetupGrpcClient() {
	var err error
	srv := config.LoadServer()
	Connection, err = grpc.Dial(srv.GRPCClientHost+":"+srv.GRPCClientPort, grpc.WithInsecure(), grpc.WithInsecure(), grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(20*1024*1024)))

	if err != nil {
		logger.FatalString("grpc", "grpc连接失败", err.Error())
	}

	return
}
