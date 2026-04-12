package make

import (
	"fmt"
	"github.com/spf13/cobra"
)

var Seeder = &cobra.Command{
	Use:   "seeder",
	Short: "Create seeder file, example: make seeder user",
	Run:   runMakeSeeder,
	Args:  cobra.ExactArgs(1),
}

func runMakeSeeder(cmd *cobra.Command, args []string) {

	model := makeModelFromString(args[0])

	filePath := fmt.Sprintf("database/seeders/%s.go", model.PackageName)

	createFileFromStub(filePath, "seeder/seeder", model)
}
