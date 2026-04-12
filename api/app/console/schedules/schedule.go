package schedules

import (
	"fmt"
	"github.com/robfig/cron/v3"
	"github.com/allotroper/floqex/api/library/console"
)

type Schedule interface {
	Schedule() string
	Run()
}

func BuildSchedules(scheduler *cron.Cron, schedules []Schedule) {
	for _, schedule := range schedules {
		_, err := scheduler.AddJob(schedule.Schedule(), schedule)
		if err != nil {
			console.Error(fmt.Sprintf("Failed to add schedule %s: %s", schedule.Schedule(), err.Error()))
		}
	}
}
