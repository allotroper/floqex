package main

import (
	"fmt"
	"os"

	kernel "github.com/allotroper/floqex/microservice/app/console"
	"github.com/allotroper/floqex/microservice/app/console/commands"
	initConfig "github.com/allotroper/floqex/microservice/config"
	"github.com/allotroper/floqex/microservice/core"
	"github.com/allotroper/floqex/microservice/library/app"
	"github.com/allotroper/floqex/microservice/library/console"
	"github.com/allotroper/floqex/microservice/library/grpc"
	"github.com/allotroper/floqex/microservice/library/storage/minio"
	"github.com/spf13/cobra"
)

func init() {
	initConfig.Initialize()
}

func main() {
	var rootCommand = &cobra.Command{
		Use:   "serve",
		Short: "floqex microservice",
		Long:  `Default runs "serve"; use "-h" to see subcommands.`,

		PersistentPreRun: func(_ *cobra.Command, _ []string) {
			core.InitConfig()

			app.InitTimezone()

			core.SetupLogger()

			core.SetupVector()

			core.SetupQueue()

			minio.InitMinio()

			grpc.SetupGrpcClient()
		},
	}

	kernel.AddCommands(rootCommand)
	kernel.AddSchedules()

	core.RegisterDefaultCommand(rootCommand, commands.Serve)

	core.RegisterGlobalFlags(rootCommand)

	if err := rootCommand.Execute(); err != nil {
		console.Exit(fmt.Sprintf("Failed to run app with %v: %s", os.Args, err.Error()))
	}
}
