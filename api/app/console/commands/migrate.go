package commands

import (
	"github.com/spf13/cobra"
	"github.com/allotroper/floqex/api/database/migrations"
	"github.com/allotroper/floqex/api/library/migrate"
)

var Migrate = &cobra.Command{
	Use:   "migrate",
	Short: "Run database migration",
}

var Up = &cobra.Command{
	Use:   "up",
	Short: "Run up all not migrated migrations",
	Run:   runUp,
}

var Rollback = &cobra.Command{
	Use:     "down",
	Aliases: []string{"rollback"},
	Short:   "Reverse the up command",
	Run:     runDown,
}

var Reset = &cobra.Command{
	Use:   "reset",
	Short: "Rollback all database migrations",
	Run:   runReset,
}

var Refresh = &cobra.Command{
	Use:   "refresh",
	Short: "Reset and re-run all migrations",
	Run:   runRefresh,
}

var Fresh = &cobra.Command{
	Use:   "fresh",
	Short: "Drop all tables and re-run all migrations",
	Run:   runFresh,
}

func init() {
	Migrate.AddCommand(
		Up,
		Rollback,
		Reset,
		Refresh,
		Fresh,
	)
}

func migrator() *migrate.Migrator {
	migrations.Initialize()
	return migrate.New()
}

func runUp(cmd *cobra.Command, args []string) {
	migrator().Up()
}

func runDown(cmd *cobra.Command, args []string) {
	migrator().Rollback()
}

func runReset(cmd *cobra.Command, args []string) {
	migrator().Reset()
}

func runRefresh(cmd *cobra.Command, args []string) {
	migrator().Refresh()
}

func runFresh(cmd *cobra.Command, args []string) {
	migrator().Fresh()
}
