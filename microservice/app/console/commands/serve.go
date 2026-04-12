package commands

import (
	"github.com/allotroper/floqex/microservice/app/api/http"
	"github.com/allotroper/floqex/microservice/library/grpc"
	"github.com/spf13/cobra"
)

var Serve = &cobra.Command{
	Use:   "serve",
	Short: "Start microservice (HTTP + gRPC)",
	Long:  `Default command. Starts gRPC in the background and runs the HTTP server (blocking), matching the api serve flow.`,
	Run:   runServe,
	Args:  cobra.NoArgs,
}

func runServe(_ *cobra.Command, _ []string) {
	grpc.SetupGrpcServer()
	http.Run()
}
