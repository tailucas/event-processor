package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/getsentry/sentry-go"

	amqp "github.com/rabbitmq/amqp091-go"

	configadapter "github.com/tailucas/event-processor/adapter/config"
	"github.com/tailucas/event-processor/adapter/metrics"
	rabbitmq "github.com/tailucas/event-processor/adapter/rabbitmq"
	dev "github.com/tailucas/event-processor/domain/device"
	ev "github.com/tailucas/event-processor/domain/event"
	"github.com/vmihailenco/msgpack/v5"
)

const rabbitWorkerCount = 8

// runRabbitConsumer owns the event-exchange consumer lifecycle. It reconnects
// on broker failure until the process context is cancelled.
func runRabbitConsumer(ctx context.Context, broker *rabbitmq.Broker, dialURL string, dc *configadapter.DeviceConfig, m *metrics.Metrics, exchangeName string) error {
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return nil
		}
		conn, err := amqp.Dial(dialURL)
		if err != nil {
			slog.Error("RabbitMQ dial failed", "err", err)
			if m != nil {
				m.PostMetric("error", nil, map[string]string{"class": "RabbitMq", "exception": "AMQPConnectionError"})
			}
			if !sleepContext(ctx, backoff) {
				return nil
			}
			if backoff < 30*time.Second {
				backoff *= 2
				if backoff > 30*time.Second {
					backoff = 30 * time.Second
				}
			}
			continue
		}
		backoff = time.Second
		broker.SetConnection(conn)
		slog.Info("RabbitMQ consumer connected")
		err = consumeRabbit(ctx, conn, broker, dc, m, exchangeName)
		broker.ClearConnection(conn)
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil
		}
		slog.Error("RabbitMQ consumer stopped; reconnecting", "err", err)
		if m != nil {
			m.PostMetric("error", nil, map[string]string{"class": "RabbitMq", "exception": "AMQPConnectionError"})
		}
		if !sleepContext(ctx, backoff) {
			return nil
		}
	}
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func consumeRabbit(ctx context.Context, conn *amqp.Connection, broker *rabbitmq.Broker, dc *configadapter.DeviceConfig, m *metrics.Metrics, exchangeName string) error {
	ch, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("rabbit channel: %w", err)
	}
	defer ch.Close()
	if err := ch.ExchangeDeclare(exchangeName, "topic", false, false, false, false, nil); err != nil {
		return fmt.Errorf("exchange declare: %w", err)
	}
	q, err := ch.QueueDeclare("", false, true, true, false, nil)
	if err != nil {
		return fmt.Errorf("queue declare: %w", err)
	}
	if err := ch.QueueBind(q.Name, "#", exchangeName, false, nil); err != nil {
		return fmt.Errorf("queue bind: %w", err)
	}
	if err := ch.Qos(rabbitWorkerCount, 0, false); err != nil {
		return fmt.Errorf("qos: %w", err)
	}
	msgs, err := ch.Consume(q.Name, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("consume: %w", err)
	}

	jobs := make(chan amqp.Delivery)
	var wg sync.WaitGroup
	for i := 0; i < rabbitWorkerCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for d := range jobs {
				if handleRabbitMessage(broker, dc, m, d) {
					if err := d.Ack(false); err != nil {
						slog.Warn("Cannot ack RabbitMQ delivery", "err", err)
					}
				} else if err := d.Nack(false, false); err != nil {
					slog.Warn("Cannot nack RabbitMQ delivery", "err", err)
				}
			}
		}()
	}

	var stopErr error
consumeLoop:
	for {
		select {
		case <-ctx.Done():
			break consumeLoop
		case d, ok := <-msgs:
			if !ok {
				stopErr = errors.New("delivery channel closed")
				break consumeLoop
			}
			select {
			case jobs <- d:
			case <-ctx.Done():
				break consumeLoop
			}
		}
	}
	close(jobs)
	wg.Wait()
	return stopErr
}

func handleRabbitMessage(broker *rabbitmq.Broker, dc *configadapter.DeviceConfig, m *metrics.Metrics, d amqp.Delivery) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			if m != nil {
				m.PostMetric("error", nil, map[string]string{"class": "RabbitMq", "exception": fmt.Sprint(r)})
			}
			sentry.CaptureException(fmt.Errorf("panic: %v", r))
			slog.Error("RabbitMQ consumer panic", "err", r)
			ok = false
		}
	}()
	if m != nil {
		m.PostMetric("message", nil, map[string]string{"type": "rabbitmq"})
	}
	var state dev.State
	traceparent := ""
	baggage := ""
	if d.Headers != nil {
		if v, ok := d.Headers["traceparent"]; ok {
			traceparent = fmt.Sprint(v)
		}
		if v, ok := d.Headers["baggage"]; ok {
			baggage = fmt.Sprint(v)
		}
	}
	if err := msgpack.Unmarshal(d.Body, &state); err != nil {
		slog.Error("RabbitMQ unmarshal failed", "err", err, "payload_bytes", len(d.Body))
		sentry.CaptureException(err)
		return false
	}
	if state.GetTraceparent() != "" {
		traceparent = state.GetTraceparent()
	}
	if state.GetBaggage() != "" {
		baggage = state.GetBaggage()
	}
	inputs := state.GetInputs()
	if inputs == nil {
		slog.Warn("No inputs provided in device update", "source", d.RoutingKey)
		return true
	}
	channelFactory := func() (ev.TriggerPublisher, error) {
		ch, err := broker.Channel()
		if err != nil {
			return nil, err
		}
		return ch, nil
	}
	for _, device := range inputs {
		typed := device.GetDeviceByType()
		e := &ev.Event{
			ChannelFactory: channelFactory,
			Source:         d.RoutingKey,
			Device:         typed,
			Traceparent:    traceparent,
			Baggage:        baggage,
			InitTime:       time.Now().UnixMilli(),
		}
		e.Run(dc)
	}
	return true
}
