package main

import (
	"fmt"

	kernel "github.com/allotroper/floqex/api/app/console"
	"github.com/allotroper/floqex/api/app/console/commands"
	initConfig "github.com/allotroper/floqex/api/config"
	"github.com/allotroper/floqex/api/core"
	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/casbin"
	config "github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/console"
	"github.com/allotroper/floqex/api/library/grpc"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/allotroper/floqex/api/library/storage/minio"
	"github.com/spf13/cobra"
)

func init() {
	initConfig.Initialize()
}

func main() {
	var rootCommand = &cobra.Command{
		Use:   "serve",
		Short: "floqex api server",
		Long:  `Default will run "serve" command, you can use "-h" flag to see all subcommands`,

		PersistentPreRun: func(command *cobra.Command, args []string) {
			config.InitConfig(core.Env)

			app.InitTimezone()

			core.SetupLogger()

			core.SetupDB()

			if command.Parent() == commands.Admin || command.Parent() == commands.Migrate {
				return
			}

			core.SetupRedis()

			core.SetupCache()

			core.SetupQueue()

			casbin.Init()

			snowflake.InitSnowflakeNode()

			grpc.SetupGrpcClient()

			minio.InitMinio()
		},
	}

	kernel.AddCommands(rootCommand)
	kernel.AddSchedules()

	core.RegisterDefaultCommand(rootCommand, commands.Serve)

	core.RegisterGlobalFlags(rootCommand)

	if err := rootCommand.Execute(); err != nil {
		console.Exit(fmt.Sprintf("Failed to run app: %s", err.Error()))
	}
}
