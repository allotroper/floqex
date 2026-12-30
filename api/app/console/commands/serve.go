package commands

import (
	"context"

	"github.com/allotroper/floqex/api/app/services/dataset"
	"github.com/allotroper/floqex/api/core"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/console"
	"github.com/allotroper/floqex/api/library/grpc"
	"github.com/allotroper/floqex/api/library/logger"

	"github.com/gin-gonic/gin"
	"github.com/spf13/cobra"
)

// Serve represents the available web sub-command.
var Serve = &cobra.Command{
	Use:   "serve",
	Short: "Start web server",
	Run:   runWeb,
	Args:  cobra.NoArgs,
}

func runWeb(cmd *cobra.Command, args []string) {
	gin.SetMode(gin.ReleaseMode)

	router := gin.New()

	core.SetupRoute(router)
	grpc.SetupGrpcServer()

	ctx, cancel := context.WithCancel(cmd.Context())
	defer cancel()
	go dataset.RunImageIndexWorker(ctx)

	err := router.Run(":" + config.Get("app.port"))
	if err != nil {
		logger.ErrorString("CMD", "serve", err.Error())
		console.Exit("Unable to start server, error:" + err.Error())
	}
}
