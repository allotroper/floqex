package bus

import (
	"github.com/allotroper/floqex/api/library/logger"
	libq "github.com/allotroper/floqex/api/library/queue"
)

type Dispatcher struct {
}

func (dispatcher *Dispatcher) Dispatch(command Command) string {
	if command.ShouldQueue {
		return dispatcher.dispatchToQueue(command)
	}
	dispatcher.dispatchNow(command)
	return ""
}

func (dispatcher *Dispatcher) dispatchToQueue(command Command) string {
	if libq.Connector.Driver != nil {
		return dispatcher.pushCommandToQueue(&queue{Connector: libq.Connector}, command)
	}
	dispatcher.dispatchNow(command)
	return ""
}

func (dispatcher *Dispatcher) dispatchNow(command Command) {
	err := command.Handle()
	if err != nil {
		logger.ErrorString("Bus", command.Name, err.Error())
	}
}

func (dispatcher *Dispatcher) pushCommandToQueue(q *queue, command Command) string {
	if command.Queue != nil && command.Delay != nil {
		return q.laterOn(command.Delay, command, command.Queue)
	}

	if command.Queue != nil {
		return q.pushOn(command, command.Queue)
	}

	if command.Delay != nil {
		return q.later(command.Delay, command)
	}

	return q.push(command)
}
