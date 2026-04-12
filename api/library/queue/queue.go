package queue

import (
	"sync"
)

type Service struct {
	Driver Driver
}

var once sync.Once
var Connector *Service

func InitWithMQConnector(driver Driver) {
	once.Do(func() {
		Connector = &Service{
			Driver: driver,
		}

	})
}

type Command struct {
	CommandName string
}
