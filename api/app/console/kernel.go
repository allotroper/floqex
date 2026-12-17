package console

import (
	"github.com/allotroper/floqex/api/app/console/commands"
	cmake "github.com/allotroper/floqex/api/app/console/commands/make"
	"github.com/allotroper/floqex/api/app/console/schedules"

	"github.com/robfig/cron/v3"
	"github.com/spf13/cobra"
)

var scheduler *cron.Cron

func AddCommands(comm *cobra.Command) {
	comm.AddCommand(
		commands.Serve,
		commands.HarnessWorker,
		commands.HarnessSubmit,
		commands.Admin,
		commands.Key,
		commands.Id,
		commands.Migrate,
		commands.Seed,
		commands.Cache,
		cmake.Make,
	)
}

func AddSchedules() {
	scheduler = cron.New(cron.WithSeconds())

	schedules.BuildSchedules(scheduler, []schedules.Schedule{})

	scheduler.Start()
}
