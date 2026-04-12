package grpc

import (
	"fmt"
	"github.com/allotroper/floqex/microservice/app/rpc/services"
	"github.com/allotroper/floqex/microservice/config"
	"github.com/allotroper/floqex/microservice/library/console"
	"github.com/allotroper/floqex/microservice/library/logger"
	"google.golang.org/grpc"
	"net"
	"sync"
)

var once sync.Once

var Server *grpc.Server

func SetupGrpcServer() {
	go func() {
		once.Do(func() {
			Server = grpc.NewServer(
				grpc.MaxRecvMsgSize(20*1024*1024),
				grpc.MaxSendMsgSize(20*1024*1024),
			)

			port := config.LoadServer().GRPCListenPort
			lis, err := net.Listen("tcp", ":"+port)
			if err != nil {
				logger.ErrorString("Rpc", "Server Listening", fmt.Sprintf("net.Listen err: %v", err))
				console.Exit("Unable to start server, error:" + err.Error())
				return
			}

			logger.InfoString("Rpc", "Listening", "Rpc Server Listening and serving on :"+port)

			services.SetupService(Server)

			err = Server.Serve(lis)
			if err != nil {
				logger.ErrorString("Rpc", "Server Listening", fmt.Sprintf("Server.Serve err: %v", err))
				console.Exit("Unable to start server, error:" + err.Error())
				return
			}

		})
	}()
}
