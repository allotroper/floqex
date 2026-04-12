package make

import (
	"fmt"
	"github.com/spf13/cobra"
	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/console"
)

var Migration = &cobra.Command{
	Use:   "migration",
	Short: "Create a migration file, example: make migration add_users_table",
	Run:   runMakeMigration,
	Args:  cobra.ExactArgs(1),
}

func runMakeMigration(cmd *cobra.Command, args []string) {

	model := makeModelFromString(args[0])
	fileName := app.TimeNow().Format("2006_01_02_150405") + "_" + model.PackageName

	createFileFromStub(
		fmt.Sprintf("database/migrations/%s.go", fileName),
		"migration/migration", model, map[string]string{"{{FileName}}": fileName},
	)

	console.Success("Migration file created，after modify it, use `migrate up` to migrate database.")
}
