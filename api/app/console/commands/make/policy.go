package make

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var Policy = &cobra.Command{
	Use:   "policy",
	Short: "Create policy file, example: make policy user",
	Run:   runMakePolicy,
	Args:  cobra.ExactArgs(1),
}

func runMakePolicy(cmd *cobra.Command, args []string) {

	model := makeModelFromString(args[0])

	os.MkdirAll("app/policies", os.ModePerm)

	filePath := fmt.Sprintf("app/policies/%s.go", model.PackageName)

	createFileFromStub(filePath, "policy/policy", model)
}
