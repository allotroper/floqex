package bus

import "time"

type Command struct {
	CorrelationId *string
	Queue         *string
	Delay         *time.Time
	Name          string
	Container     string
	ShouldQueue   bool
	Handler
}

type Handler interface {
	Handle() error
}
