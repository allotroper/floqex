package console

import (
	"github.com/allotroper/floqex/microservice/app/console/commands"
	"github.com/spf13/cobra"
)

func AddCommands(comm *cobra.Command) {
	comm.AddCommand(commands.Serve)
}

func AddSchedules() {
	
}
