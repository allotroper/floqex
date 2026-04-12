package grpc

import (
	"google.golang.org/grpc"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/logger"
)

var Connection *grpc.ClientConn

const RecvStopTag = "RecvStop"

func SetupGrpcClient() {
	var err error
	Connection, err = grpc.Dial(config.GetString("grpc.client.host")+":"+config.GetString("grpc.client.port"), grpc.WithInsecure(), grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(20*1024*1024)))

	if err != nil {
		logger.FatalString("grpc", "grpc连接失败", err.Error())
	}

	return
}
