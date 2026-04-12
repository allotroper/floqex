package commands

import (
	"github.com/spf13/cobra"
	"github.com/allotroper/floqex/api/database/seeders"
	"github.com/allotroper/floqex/api/library/console"
	"github.com/allotroper/floqex/api/library/seed"
)

var Seed = &cobra.Command{
	Use:   "seed",
	Short: "Insert fake data to the database",
	Run:   runSeeders,
	Args:  cobra.MaximumNArgs(1),
}

func runSeeders(cmd *cobra.Command, args []string) {
	seeders.Initialize()
	if len(args) > 0 {
		name := args[0]
		seeder := seed.GetSeeder(name)
		if len(seeder.Name) > 0 {
			seed.RunSeeder(name)
		} else {
			console.Error("Seeder not found: " + name)
		}
	} else {
		seed.RunAll()
		console.Success("Done seeding.")
	}
}
