package grpc

import (
	"fmt"
	"google.golang.org/grpc"
	"net"
	"sync"
	"github.com/allotroper/floqex/api/app/rpc/services"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/console"
	"github.com/allotroper/floqex/api/library/logger"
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

			lis, err := net.Listen("tcp", ":"+config.GetString("grpc.server.port"))
			if err != nil {
				logger.ErrorString("Rpc", "Server Listening", fmt.Sprintf("net.Listen err: %v", err))
				console.Exit("Unable to start server, error:" + err.Error())
				return
			}

			logger.InfoString("Rpc", "Listening", "Rpc Server Listening and serving on :"+config.GetString("grpc.server.port"))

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
