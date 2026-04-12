package make

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

var Request = &cobra.Command{
	Use:   "request",
	Short: "Create request file, example make request user",
	Run:   runMakeRequest,
	Args:  cobra.ExactArgs(1),
}

func runMakeRequest(cmd *cobra.Command, args []string) {
	array := strings.Split(args[0], "/")
	path, name := strings.ToLower(strings.Join(array[:len(array)-1], "/")), array[len(array)-1]
	model := makeModelFromString(name)

	filePath := fmt.Sprintf("app/http/requests/%s/%s_request.go", path, model.PackageName)

	createFileFromStub(filePath, "request/request", model)
}
