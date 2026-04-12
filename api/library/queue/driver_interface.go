package queue

import (
	"time"
)

type Driver interface {
	connect(cfg Config) error
	ListenMessageQueue(queueName string, messageChan chan<- []byte)
	Push(container map[string]interface{}, queue *string, correlationId *string) string
	Later(time *time.Time, container map[string]interface{}, queue *string, correlationId *string) string
}
