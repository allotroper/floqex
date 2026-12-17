package wakeup_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/services/harness/wakeup"
	"github.com/streadway/amqp"
)

const testVhost = "floqex-harness-test"

func configure(t *testing.T, addr string) {
	t.Helper()
	host, port, err := net.SplitHostPort(addr)
	if err != nil || !net.ParseIP(host).IsLoopback() || port == "5672" {
		t.Fatal("use a disposable loopback RabbitMQ on a random port")
	}
	const prefix = "APPENV_QUEUE.CONNECTIONS.RABBITMQ.HOSTS."
	t.Setenv(prefix+"HOST", host)
	t.Setenv(prefix+"PORT", port)
	t.Setenv(prefix+"USER", "guest")
	t.Setenv(prefix+"PASSWORD", "guest")
	t.Setenv(prefix+"VHOST", testVhost)
}

func start(t *testing.T, next func(context.Context) (wakeup.Notice, bool, error), sent, consume func(context.Context, wakeup.Notice) error) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := wakeup.Run(ctx, next, sent, consume); !errors.Is(err, context.Canceled) {
			t.Errorf("unexpected worker exit: %v", err)
		}
	}()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("worker did not stop")
		}
	}
	t.Cleanup(stop)
	return stop
}

func TestWakeupCancellation(t *testing.T) {
	// A TCP peer that accepts the AMQP header but never completes the handshake.
	l, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	configure(t, l.Addr().String())
	next := func(context.Context) (wakeup.Notice, bool, error) {
		t.Error("read outbox before connecting")
		return wakeup.Notice{}, false, nil
	}
	unexpected := func(context.Context, wakeup.Notice) error {
		t.Error("unexpected notice")
		return nil
	}
	stop := start(t, next, unexpected, unexpected)
	l.SetDeadline(time.Now().Add(3 * time.Second))
	conn, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	var header [8]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil || string(header[:4]) != "AMQP" {
		t.Fatalf("missing handshake: %v", err)
	}
	stop()
	if _, err := conn.Read(header[:]); !errors.Is(err, io.EOF) {
		t.Fatalf("socket still open: %v", err)
	}
}

func receive[T any](t *testing.T, c <-chan T) T {
	t.Helper()
	select {
	case v, ok := <-c:
		if !ok {
			t.Fatal("channel closed")
		}
		return v
	case <-time.After(8 * time.Second):
		t.Fatal("timed out waiting for RabbitMQ")
		var zero T
		return zero
	}
}

// Only opt in with an empty, disposable RabbitMQ and a floqex-harness-test vhost.
func TestWakeupRabbitMQ(t *testing.T) {
	addr := os.Getenv("FLOQEX_TEST_HARNESS_AMQP_ADDR")
	if addr == "" {
		t.Skip("requires an isolated RabbitMQ")
	}
	configure(t, addr)
	broker, err := amqp.Dial("amqp://" + addr + "/" + testVhost)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { broker.Close() })
	const queue = "floqex.harness.wakeup.v1"
	probe, err := broker.Channel()
	if err != nil {
		t.Fatal(err)
	}
	var missing *amqp.Error
	if _, err := probe.QueueInspect(queue); !errors.As(err, &missing) || missing.Code != amqp.NotFound {
		t.Fatal("requires a fresh broker with no existing wakeup queue")
	}
	ch, err := broker.Channel()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ch.QueueDeclare(queue, true, false, false, false, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ch.QueueDelete(queue, false, false, false) })
	// Capture the actual wire format before passing the delivery to Run.
	capture, err := ch.Consume(queue, "probe", false, false, false, false, amqp.Table{"x-priority": int32(10)})
	if err != nil {
		t.Fatal(err)
	}
	want := wakeup.Notice{ID: "1", RunID: "2", StepID: "3"}
	confirmed := make(chan wakeup.Notice, 2)
	received := make(chan wakeup.Notice, 8)
	pending, first := true, true
	stop := start(t, func(context.Context) (wakeup.Notice, bool, error) {
		return want, pending, nil
	}, func(_ context.Context, n wakeup.Notice) error {
		pending = false
		confirmed <- n
		return nil
	}, func(_ context.Context, n wakeup.Notice) error {
		received <- n
		if first {
			first = false
			return errors.New("simulated database outage")
		}
		return nil
	})
	d := receive(t, capture)
	if d.DeliveryMode != amqp.Persistent || d.ContentType != "application/json" || receive(t, confirmed) != want {
		t.Fatal("missing persistence or confirmation")
	}
	var body map[string]any
	if err := json.Unmarshal(d.Body, &body); err != nil || !reflect.DeepEqual(body, map[string]any{
		"version": float64(1), "outbox_id": "1", "run_id": "2", "step_id": "3",
	}) {
		t.Fatal("unexpected message fields")
	}
	if err := ch.Cancel("probe", false); err != nil {
		t.Fatal(err)
	}
	if err := d.Nack(false, true); err != nil {
		t.Fatal(err)
	}
	if receive(t, received) != want || receive(t, received) != want {
		t.Fatal("failed callback was not redelivered after reconnect")
	}
	// With prefetch 1 the final notice can only arrive after an ack and
	// rejection of the unsupported messages. Malformed notices must not loop.
	for _, raw := range []string{
		`{"version":2,"outbox_id":"4","run_id":"2","step_id":"3"}`,
		`{"version":1,"outbox_id":"4","run_id":"2"}`,
		`{"version":1,"outbox_id":"4","run_id":"2","step_id":"3","extra":true}`,
		`{"version":1,"outbox_id":"5","run_id":"2","step_id":"3"}`,
	} {
		if err := ch.Publish("", queue, true, false, amqp.Publishing{Body: []byte(raw)}); err != nil {
			t.Fatal(err)
		}
	}
	if got := receive(t, received); got.ID != "5" {
		t.Fatalf("unexpected delivery %v", got)
	}
	t.Run("notice_ids", func(t *testing.T) {
		// PostgreSQL int8 excludes the last invalid value. Any requeue would
		// also prevent delivery of the valid upper bound with prefetch one.
		for _, raw := range []string{
			`{"version":1,"outbox_id":"abc","run_id":"2","step_id":"3"}`,
			`{"version":1,"outbox_id":"1","run_id":"+2","step_id":"3"}`,
			`{"version":1,"outbox_id":"1","run_id":"2","step_id":"03"}`,
			`{"version":1,"outbox_id":"0","run_id":"2","step_id":"3"}`,
			`{"version":1,"outbox_id":"1","run_id":"-2","step_id":"3"}`,
			`{"version":1,"outbox_id":"1","run_id":"2","step_id":" 3"}`,
			`{"version":1,"outbox_id":"9223372036854775808","run_id":"2","step_id":"3"}`,
			`{"version":1,"outbox_id":"9223372036854775807","run_id":"2","step_id":"3"}`,
		} {
			if err := ch.Publish("", queue, true, false, amqp.Publishing{Body: []byte(raw)}); err != nil {
				t.Fatal(err)
			}
		}
		if got := receive(t, received); got.ID != "9223372036854775807" {
			t.Fatalf("invalid notice reached the scheduler: %v", got)
		}
		if q, err := ch.QueueInspect(queue); err != nil || q.Messages != 0 {
			t.Fatalf("unexpected requeued notices: %d, error: %v", q.Messages, err)
		}
	})
	stop()

	// Remove the queue between registration and publishing. RabbitMQ can
	// confirm a returned message, but the outbox must remain unsent.
	attempt := 0
	stop = start(t, func(context.Context) (wakeup.Notice, bool, error) {
		attempt++
		switch attempt {
		case 1:
			if _, err := ch.QueueDelete(queue, false, false, false); err != nil {
				t.Errorf("remove test queue: %v", err)
			}
			return wakeup.Notice{ID: "6", RunID: "2", StepID: "3"}, true, nil
		case 2:
			return want, true, nil
		}
		return wakeup.Notice{}, false, nil
	}, func(_ context.Context, n wakeup.Notice) error {
		confirmed <- n
		return nil
	}, func(context.Context, wakeup.Notice) error { return nil })
	if got := receive(t, confirmed); got != want {
		t.Fatalf("unroutable message marked sent: %v", got)
	}
	stop()
}
