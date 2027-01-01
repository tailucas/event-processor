package main

import (
	"fmt"

	"github.com/tailucas/event-processor/adapter/metrics"
	"github.com/getsentry/sentry-go"
	"log/slog"

	amqp "github.com/rabbitmq/amqp091-go"

	configadapter "github.com/tailucas/event-processor/adapter/config"
	dev "github.com/tailucas/event-processor/domain/device"
	ev "github.com/tailucas/event-processor/domain/event"
	"github.com/vmihailenco/msgpack/v5"
)

func startRabbitConsumer(conn *amqp.Connection, dc *configadapter.DeviceConfig, m *metrics.Metrics) {
	if conn == nil {
		return
	}
	ch, err := conn.Channel()
	if err != nil {
		slog.Error("rabbit channel", "err", err)
		return
	}
	exchangeName := "home_automation"
	if err := ch.ExchangeDeclare(exchangeName, "topic", true, false, false, false, nil); err != nil {
		slog.Warn("exchange declare", "err", err)
	}
	q, err := ch.QueueDeclare("", false, true, true, false, nil)
	if err != nil {
		slog.Error("queue declare", "err", err)
		return
	}
	if err := ch.QueueBind(q.Name, "#", exchangeName, false, nil); err != nil {
		slog.Warn("queue bind", "err", err)
	}
	msgs, err := ch.Consume(q.Name, "", true, false, false, false, nil)
	if err != nil {
		slog.Error("consume", "err", err)
		return
	}
	go func() {
		for d := range msgs {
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
				slog.Error("rabbit unmarshal", "err", err)
				sentry.CaptureException(err)
				continue
			}
			if state.GetTraceparent() != "" {
				traceparent = state.GetTraceparent()
			}
			if state.GetBaggage() != "" {
				baggage = state.GetBaggage()
			}
			for _, device := range state.GetInputs() {
				devCopy := device
				e := &ev.Event{
					Conn: conn,
					ChannelFactory: func() (ev.TriggerPublisher, error) {
						return conn.Channel()
					},
					Source:      d.RoutingKey,
					Device:      &devCopy,
					Traceparent: traceparent,
					Baggage:     baggage,
				}
				e.Run(dc)
			}
		}
	}()
}
