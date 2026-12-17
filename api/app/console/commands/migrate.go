package commands

import (
	"os"

	"github.com/allotroper/floqex/api/database/migrations"
	"github.com/allotroper/floqex/api/library/migrate"
	"github.com/spf13/cobra"
)

var Migrate = &cobra.Command{
	Use:   "migrate",
	Short: "Run database migration",
}

var Up = &cobra.Command{
	Use:   "up",
	Short: "Run up all not migrated migrations",
	RunE:  runUp,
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
	RunE:  runRefresh,
}

var Fresh = &cobra.Command{
	Use:   "fresh",
	Short: "Drop all tables and re-run all migrations",
	RunE:  runFresh,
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

// MigrateOnAirReload runs the migrations registered by the newly built API.
// Air restarts the web process without re-running Docker's entrypoint. Leave
// administrator bootstrap to the explicit migrate command on initial startup.
func MigrateOnAirReload() error {
	if os.Getenv("USE_AIR") != "true" {
		return nil
	}
	return migrator().Up()
}

func runUp(cmd *cobra.Command, args []string) error {
	if err := migrator().Up(); err != nil {
		return err
	}
	return bootstrapAdmin(cmd)
}

func runDown(cmd *cobra.Command, args []string) {
	migrator().Rollback()
}

func runReset(cmd *cobra.Command, args []string) {
	migrator().Reset()
}

func runRefresh(cmd *cobra.Command, args []string) error {
	migrator().Refresh()
	return bootstrapAdmin(cmd)
}

func runFresh(cmd *cobra.Command, args []string) error {
	migrator().Fresh()
	return bootstrapAdmin(cmd)
}
