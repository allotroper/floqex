package core

import (
	"github.com/spf13/cast"
	"github.com/allotroper/floqex/microservice/app/jobs"
)

func SetupQueue() {
	mq := Config().RabbitMQ
	go jobs.Handler(mq.Host, cast.ToInt(mq.Port), mq.VHost, mq.User, mq.Password)
}
