// Package wakeup carries scheduling hints. Durable work and ownership stay in the database.
package wakeup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"strconv"
	"time"

	"github.com/allotroper/floqex/api/library/config"
	"github.com/streadway/amqp"
)

const (
	queueName = "floqex.harness.wakeup.v1"
	version   = 1
	ioTimeout = 5 * time.Second
)

type Notice struct {
	ID     string `json:"outbox_id"`
	RunID  string `json:"run_id"`
	StepID string `json:"step_id"`
}

type message struct {
	Version int `json:"version"`
	Notice
}

func (n Notice) valid() bool {
	// All three IDs are positive PostgreSQL bigint keys. Reject bad broker
	// input before it can cause a database error and repeated redelivery.
	for _, id := range [...]string{n.ID, n.RunID, n.StepID} {
		if len(id) == 0 || len(id) > 19 || id[0] < '1' || id[0] > '9' {
			return false
		}
		if _, err := strconv.ParseInt(id, 10, 64); err != nil {
			return false
		}
	}
	return true
}

type callbacks struct {
	next          func(context.Context) (Notice, bool, error)
	sent, consume func(context.Context, Notice) error
}

// Run reconnects until ctx is canceled. Run it separately from the database
// scanner. Callbacks must honor ctx and tolerate duplicate notices, including a
// consumer observing a notice before the publisher has recorded its confirm.
func Run(ctx context.Context, next func(context.Context) (Notice, bool, error), sent, consume func(context.Context, Notice) error) error {
	if next == nil || sent == nil || consume == nil {
		return errors.New("wakeup requires next, sent and consume callbacks")
	}
	const prefix = "queue.connections.rabbitmq."
	addr := net.JoinHostPort(config.GetString(prefix+"hosts.host"), strconv.Itoa(config.GetInt(prefix+"hosts.port")))
	cfg := amqp.Config{
		SASL: []amqp.Authentication{&amqp.PlainAuth{
			Username: config.GetString(prefix + "hosts.user"),
			Password: config.GetString(prefix + "hosts.password"),
		}},
		Vhost:     config.GetString(prefix+"hosts.vhost", "/"),
		Heartbeat: time.Duration(config.GetInt(prefix+"options.heartbeat", 10)) * time.Second,
		Locale:    "en_US",
	}
	cb := callbacks{next: next, sent: sent, consume: consume}
	for ctx.Err() == nil {
		err := cb.session(ctx, addr, cfg)
		if ctx.Err() != nil {
			break
		}
		// Only log a local failure description, never raw broker or callback data.
		slog.Warn("harness wakeup retrying", "reason", err)
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
	return ctx.Err()
}

// The AMQP client clears its initial socket deadline after the handshake.
// Bound subsequent writes too, including acknowledgements and heartbeats.
type socket struct{ net.Conn }

func (c socket) Write(b []byte) (int, error) {
	if err := c.SetWriteDeadline(time.Now().Add(ioTimeout)); err != nil {
		return 0, err
	}
	return c.Conn.Write(b)
}

func (cb callbacks) session(ctx context.Context, addr string, cfg amqp.Config) error {
	conn, err := (&net.Dialer{Timeout: ioTimeout}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return errors.New("dial failed")
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	setup := time.AfterFunc(ioTimeout, func() { conn.Close() })
	defer setup.Stop()
	broker, err := amqp.Open(socket{conn}, cfg)
	if err != nil {
		return errors.New("handshake failed")
	}
	ch, err := broker.Channel()
	if err != nil {
		return errors.New("open channel failed")
	}
	if _, err := ch.QueueDeclare(queueName, true, false, false, false, nil); err != nil {
		return errors.New("declare queue failed")
	}
	if ch.Qos(1, 0, false) != nil || ch.Confirm(false) != nil {
		return errors.New("set prefetch or confirmation mode failed")
	}
	acks := ch.NotifyPublish(make(chan amqp.Confirmation, 1))
	returns := ch.NotifyReturn(make(chan amqp.Return, 1))
	deliveries, err := ch.Consume(queueName, "", false, false, false, false, nil)
	if err != nil || !setup.Stop() {
		return errors.New("start consumer failed")
	}

	poll := time.NewTimer(0)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case d, ok := <-deliveries:
			if !ok {
				return errors.New("consumer stopped")
			}
			if err := cb.handle(ctx, d); err != nil {
				return err
			}
		case <-poll.C:
			n, ok, err := cb.next(ctx)
			if err != nil {
				return errors.New("read outbox failed")
			}
			if !ok {
				poll.Reset(500 * time.Millisecond)
				continue
			}
			if !n.valid() {
				return errors.New("invalid outbox notice")
			}
			if err := publish(ctx, ch, n, acks, returns); err != nil {
				return err
			}
			if err := cb.sent(ctx, n); err != nil {
				return errors.New("record confirmation failed")
			}
			poll.Reset(0)
		}
	}
}

func publish(ctx context.Context, ch *amqp.Channel, n Notice, acks <-chan amqp.Confirmation, returns <-chan amqp.Return) error {
	// One publish in flight. A missing confirm leaves the outbox row pending.
	body, err := json.Marshal(message{Version: version, Notice: n})
	if err != nil || ch.Publish("", queueName, true, false, amqp.Publishing{
		ContentType: "application/json", DeliveryMode: amqp.Persistent, Body: body,
	}) != nil {
		return errors.New("publish failed")
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(ioTimeout):
		return errors.New("confirmation timed out")
	case ack, ok := <-acks:
		if !ok || !ack.Ack {
			return errors.New("publish unconfirmed")
		}
	}
	// RabbitMQ sends basic.return before confirming an unroutable mandatory
	// publication. Check after the confirm so simultaneous readiness is safe.
	select {
	case <-returns:
		return errors.New("publish unroutable")
	default:
		return nil
	}
}

func (cb callbacks) handle(ctx context.Context, d amqp.Delivery) error {
	var m message
	dec := json.NewDecoder(bytes.NewReader(d.Body))
	dec.DisallowUnknownFields()
	if !json.Valid(d.Body) || dec.Decode(&m) != nil || m.Version != version || !m.valid() {
		if d.Reject(false) != nil {
			return errors.New("reject invalid notice failed")
		}
		return nil
	}
	if err := cb.consume(ctx, m.Notice); err != nil {
		// End this session after requeue to avoid a tight redelivery loop.
		_ = d.Nack(false, true)
		return errors.New("consume notice failed")
	}
	if d.Ack(false) != nil {
		return errors.New("acknowledge notice failed")
	}
	return nil
}
