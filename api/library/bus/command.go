package bus

import "time"

func (c Command) OnQueue(queue string) Command {
	c.Queue = &queue

	return c
}

func (c Command) OnDelay(delay time.Time) Command {
	c.Delay = &delay

	return c
}

func (c Command) SetCorrelationId(id string) Command {
	c.CorrelationId = &id

	return c
}
