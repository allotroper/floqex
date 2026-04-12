package bus

import (
	"encoding/json"
	"reflect"
)

func QueueName(name string) *string {
	return &name
}

func NewJob(job interface{}, shouldQueue bool) Command {
	container, _ := json.Marshal(job)
	return Command{
		Name:        reflect.TypeOf(job).Name(),
		Container:   string(container),
		ShouldQueue: shouldQueue,
	}
}
