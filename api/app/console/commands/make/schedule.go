package make

import (
	"fmt"
	"github.com/spf13/cobra"
	"github.com/allotroper/floqex/api/library/console"
)

var Schedule = &cobra.Command{
	Use:   "schedule",
	Short: "Create a schedule, example: make schedule notification_scheduler",
	Run:   runMakeSchedule,
	Args:  cobra.ExactArgs(1),
}

func runMakeSchedule(cmd *cobra.Command, args []string) {

	model := makeModelFromString(args[0])

	filePath := fmt.Sprintf("app/console/schedules/%s.go", model.PackageName)

	createFileFromStub(filePath, "schedule/schedule", model)

	console.Success("schedule name:" + model.PackageName)
	console.Warning("please edit app/console/kernel.go's console.AddSchedules slice to register schedule")
}
