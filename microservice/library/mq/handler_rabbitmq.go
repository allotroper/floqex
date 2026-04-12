package mq

import (
	"fmt"
	"github.com/streadway/amqp"
	"time"
	"github.com/allotroper/floqex/microservice/library/logger"
)

type RabbitMQConnector struct {
	Connection *amqp.Connection
	Channel    *amqp.Channel
}

func (connector *RabbitMQConnector) Connect(connString string) error {
	conn, err := amqp.Dial(connString)
	if err != nil {
		return fmt.Errorf(" Connection Error: %v", err)
	}
	connector.Connection = conn

	ch, err := connector.Connection.Channel()
	if err != nil {
		return fmt.Errorf(" Channel Error: %v", err)
	}
	connector.Channel = ch

	return nil
}

func (connector *RabbitMQConnector) ListenMessageQueue(host string, port int, vhost string, username string, password string, queueName string, messageChan chan<- []byte) {
	defer func() {
		if err := recover(); err != nil {
			time.Sleep(5 * time.Second)
			logger.ErrorString("Queue", "RabbitMQ Listen", fmt.Sprintf("Listen Queue Recovered from panic: %v", err))
			connector.ListenMessageQueue(host, port, vhost, username, password, queueName, messageChan)
		}
	}()

	connString := fmt.Sprintf("amqp://%s:%s@%s:%d/%s", username, password, host, port, vhost)

	err := connector.Connect(connString)
	if err != nil {
		panic(err.Error())
	}

	defer connector.Connection.Close()
	defer connector.Channel.Close()

	queue, err := connector.Channel.QueueDeclare(
		queueName, // 队列名称
		true,      // 是否持久化
		false,     // 是否自动删除
		false,     // 是否排他性
		false,     // 是否等待服务器响应
		nil,       // 其他属性
	)
	if err != nil {
		logger.ErrorString("Queue", "RabbitMQ Listen", fmt.Sprintf("无法声明队列: %v", err))
		return
	}

	err = connector.Channel.QueueBind(
		queue.Name,   // 队列名称
		"",           // routing key
		"amq.direct", // 交换机名称
		false,
		nil,
	)
	if err != nil {
		logger.ErrorString("Queue", "RabbitMQ Listen", fmt.Sprintf("无法绑定队列: %v", err))
		return
	}

	msgs, err := connector.Channel.Consume(
		queue.Name, // 队列名称
		"",         // 消费者标签
		true,       // 是否自动应答
		false,      // 是否排他性
		false,      // 是否阻塞
		false,      // 是否等待服务器响应
		nil,        // 其他属性
	)
	if err != nil {
		logger.ErrorString("Queue", "RabbitMQ Listen", fmt.Sprintf("无法消费消息: %v", err))
		return
	}

	closeChan := make(chan *amqp.Error, 1)
	notifyClose := connector.Channel.NotifyClose(closeChan)

	logger.InfoString("Queue", "RabbitMQ Listen", fmt.Sprintf("%s : 等待接收消息... \n", queueName))

	for {
		select {
		case e := <-notifyClose:
			panic(e.Error())
		case msg := <-msgs:
			messageChan <- msg.Body
		}
	}

}
