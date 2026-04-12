package make

import (
	"fmt"
	"github.com/spf13/cobra"
	"github.com/allotroper/floqex/api/library/console"
)

var Command = &cobra.Command{
	Use:   "command",
	Short: "Create a command, should be snake_case, example: make command backup_database",
	Run:   runMakeCommand,
	Args:  cobra.ExactArgs(1),
}

func runMakeCommand(cmd *cobra.Command, args []string) {

	model := makeModelFromString(args[0])

	filePath := fmt.Sprintf("app/console/commands/%s.go", model.PackageName)

	createFileFromStub(filePath, "cmd", model)

	console.Success("command name:" + model.PackageName)
	console.Success("command variable name: cmd.Cmd" + model.StructName)
	console.Warning("please edit main.go's app.Commands slice to register command")
}
