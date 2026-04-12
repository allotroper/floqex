package make

import (
	"fmt"
	"strings"
	"github.com/allotroper/floqex/api/library/console"

	"github.com/spf13/cobra"
)

var Controller = &cobra.Command{
	Use:   "controller",
	Short: "Create controller, example: make controller v1/user",
	Run:   runMakeController,
	Args:  cobra.ExactArgs(1),
}

func runMakeController(cmd *cobra.Command, args []string) {

	array := strings.Split(args[0], "/")
	if len(array) < 2 {
		console.Exit("controller name format: v1/user")
	}

	path, name := strings.ToLower(strings.Join(array[:len(array)-1], "/")), array[len(array)-1]
	model := makeModelFromString(name)

	filePath := fmt.Sprintf("app/http/controllers/%s/%s.go", path, model.PackageName)

	createFileFromStub(filePath, "controller/controller", model)
}
