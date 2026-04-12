package services

import (
	"google.golang.org/grpc"
	callbackServer "github.com/allotroper/floqex/api/app/rpc/pb/server/callback"
	"github.com/allotroper/floqex/api/app/rpc/services/callback"
)

func SetupService(server *grpc.Server) {
	callbackServer.RegisterCallbackServiceServer(server, new(callback.Service))
}
