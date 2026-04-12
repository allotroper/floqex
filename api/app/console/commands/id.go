package commands

import (
	"github.com/spf13/cast"
	"github.com/allotroper/floqex/api/library/console"
	"github.com/allotroper/floqex/api/library/snowflake"

	"github.com/spf13/cobra"
)

var Id = &cobra.Command{
	Use:   "id",
	Short: "Generate Id, will print the generated Id",
}

var SnowFlake = &cobra.Command{
	Use:   "snowflake",
	Short: "Run up all not migrated migrations",
	Run:   runSnowFlakeGenerate,
}

func init() {
	Id.AddCommand(
		SnowFlake,
	)
}

func runSnowFlakeGenerate(cmd *cobra.Command, args []string) {
	console.Success("---")
	console.Success("Generate SnowFlake Id:")
	console.Success(cast.ToString(snowflake.GetInt64ID()))
	console.Success("---")
}
