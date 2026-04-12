package commands

import (
	"github.com/allotroper/floqex/api/library/console"
	"github.com/allotroper/floqex/api/library/helpers"

	"github.com/spf13/cobra"
)

var Key = &cobra.Command{
	Use:   "key",
	Short: "Generate App Key, will print the generated Key",
	Run:   runKeyGenerate,
	Args:  cobra.NoArgs,
}

func runKeyGenerate(cmd *cobra.Command, args []string) {
	console.Success("---")
	console.Success("Generate App Key:")
	console.Success(helpers.RandomString(32))
	console.Success("---")
	console.Warning("please go to .env file to change the APP_KEY option")
}
