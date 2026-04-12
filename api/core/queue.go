package core

import (
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/queue"
)

func SetupQueue() {
	switch config.GetString("queue.default") {
	case "rabbitmq":
		driver := queue.NewRabbitMQConnector()
		queue.InitWithMQConnector(driver)
	case "sync":
		queue.InitWithMQConnector(nil)
	default:
		panic("queue adapter not exists: " + config.GetString("queue.default"))
	}
}
