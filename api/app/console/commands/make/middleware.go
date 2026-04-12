package make

import (
	"fmt"
	"github.com/spf13/cobra"
)

var Middleware = &cobra.Command{
	Use:   "middleware",
	Short: "Create middleware file, example: make middleware cors",
	Run:   runMakeMiddleware,
	Args:  cobra.ExactArgs(1),
}

func runMakeMiddleware(cmd *cobra.Command, args []string) {

	model := makeModelFromString(args[0])

	filePath := fmt.Sprintf("app/http/middlewares/%s.go", model.PackageName)

	createFileFromStub(filePath, "middleware/middleware", model)
}
