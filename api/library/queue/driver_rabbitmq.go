package queue

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/streadway/amqp"
)

const rabbitMQReconnectInterval = 5 * time.Second

type RabbitMQConnector struct {
	Config     *Config
	Connection *amqp.Connection
	Channel    *amqp.Channel
}

type Config struct {
	User     string
	Password string
	Host     string
	Port     int
	Vhost    string
}

func getRabbitMQConfig() Config {
	return Config{
		User:     config.GetString("queue.connections.rabbitmq.hosts.user"),
		Password: config.GetString("queue.connections.rabbitmq.hosts.password"),
		Host:     config.GetString("queue.connections.rabbitmq.hosts.host"),
		Port:     config.GetInt("queue.connections.rabbitmq.hosts.port"),
		Vhost:    config.GetString("queue.connections.rabbitmq.hosts.vhost"),
	}
}

func NewRabbitMQConnector() *RabbitMQConnector {
	rabbitmqctl := &RabbitMQConnector{}
	for {
		err := rabbitmqctl.connect(getRabbitMQConfig())
		if err == nil {
			break
		}
		logger.ErrorString("MQ", "RabbitMQ Connection Error", err.Error())
		time.Sleep(rabbitMQReconnectInterval)
	}
	go rabbitmqctl.watchNotifyClose()
	return rabbitmqctl
}

func (connector *RabbitMQConnector) connect(cfg Config) error {
	return connector.establishSession(cfg)
}

func (connector *RabbitMQConnector) establishSession(cfg Config) error {
	if connector.Channel != nil {
		_ = connector.Channel.Close()
		connector.Channel = nil
	}
	if connector.Connection != nil {
		_ = connector.Connection.Close()
		connector.Connection = nil
	}

	conn, err := amqp.Dial(fmt.Sprintf("amqp://%s:%s@%s:%d/%s", cfg.User, cfg.Password, cfg.Host, cfg.Port, cfg.Vhost))
	if err != nil {
		return err
	}
	connector.Connection = conn

	ch, err := connector.Connection.Channel()
	if err != nil {
		_ = connector.Connection.Close()
		connector.Connection = nil
		return err
	}
	connector.Channel = ch

	logger.InfoString("MQ", "RabbitMQ Connected", "SUCCESS")
	return nil
}

func (connector *RabbitMQConnector) watchNotifyClose() {
	for {
		ch := connector.Channel
		if ch == nil {
			time.Sleep(rabbitMQReconnectInterval)
			continue
		}

		closeChan := make(chan *amqp.Error, 1)
		ch.NotifyClose(closeChan)

		e := <-closeChan
		if e != nil {
			logger.ErrorString("MQ", "RabbitMQ channel closed", e.Error())
		} else {
			logger.ErrorString("MQ", "RabbitMQ channel closed", "connection closed")
		}

		for {
			time.Sleep(rabbitMQReconnectInterval)
			errConn := connector.establishSession(getRabbitMQConfig())
			if errConn != nil {
				logger.ErrorString("MQ", "RabbitMQ reconnect failed", errConn.Error())
				continue
			}
			break
		}
	}
}

func (connector *RabbitMQConnector) ListenMessageQueue(queueName string, messageChan chan<- []byte) {
	queue, err := connector.Channel.QueueDeclare(
		queueName,
		true,
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		logger.ErrorString("MQ", "Can't create queue", err.Error())
		return
	}

	err = connector.Channel.QueueBind(
		queue.Name,
		"",
		"amq.direct",
		false,
		nil,
	)

	if err != nil {
		logger.ErrorString("MQ", "Can't bind queue", err.Error())
		return
	}

	msgs, err := connector.Channel.Consume(
		queue.Name,
		"",
		true,
		false,
		false,
		false,
		nil,
	)

	if err != nil {
		logger.ErrorString("MQ", "Can't consume queue", err.Error())
		return
	}

	for msg := range msgs {
		messageChan <- msg.Body
	}
}

func (connector *RabbitMQConnector) Push(container map[string]interface{}, queue *string, correlationId *string) string {
	return connector.PublishMessage(container, queue, nil, correlationId)
}

func (connector *RabbitMQConnector) Later(time *time.Time, container map[string]interface{}, queue *string, correlationId *string) string {
	return connector.PublishMessage(container, queue, time, correlationId)
}

func (connector *RabbitMQConnector) PublishMessage(container map[string]interface{}, queue *string, delay *time.Time, correlationId *string) string {
	if correlationId == nil {
		correlationId = new(string)
		*correlationId = snowflake.GetStringID()
	}

	var queueName string
	if queue == nil {
		queueName = "default"
	} else {
		queueName = *queue
	}

	_, err := connector.Channel.QueueDeclare(
		*queue,
		true,
		false,
		false,
		false,
		nil,
	)

	if err != nil {
		logger.ErrorString("MQ", "Can't create queue", err.Error())
		return ""
	}

	body, _ := json.Marshal(container)

	var exchangeName string
	message := amqp.Publishing{
		ContentType:   "text/plain",
		CorrelationId: *correlationId,
		Body:          body,
	}

	if delay != nil {
		exchangeName = "delayed_exchange"
		err = connector.Channel.ExchangeDeclare(
			exchangeName,
			"x-delayed-message",
			true,
			false,
			false,
			false,
			amqp.Table{"x-delayed-type": "direct"},
		)
		if err != nil {
			logger.ErrorString("MQ", "Can't create delayed exchange", err.Error())
			return ""
		}

		err = connector.Channel.QueueBind(
			queueName,
			"",
			exchangeName,
			false,
			nil,
		)

		if err != nil {
			logger.ErrorString("MQ", "Can't bind delayed queue", err.Error())
			return ""
		}

		queueName = ""

		message.Headers = amqp.Table{
			"x-delay": app.TimeNow().Sub(*delay).Milliseconds(),
		}

	}

	err = connector.Channel.Publish(
		exchangeName,
		queueName,
		false,
		false,
		message,
	)
	if err != nil {
		logger.ErrorString("MQ", "Can't push job", err.Error())
		return ""
	}

	return *correlationId
}
