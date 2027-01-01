package main

import (
	"encoding/json"
	"log/slog"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	configadapter "github.com/tailucas/event-processor/adapter/config"
	"github.com/tailucas/event-processor/adapter/metrics"
	ev "github.com/tailucas/event-processor/domain/event"
	dev "github.com/tailucas/event-processor/domain/device"
	amqp "github.com/rabbitmq/amqp091-go"
)

func makeMqttCallback(rabbitConn *amqp.Connection, dc *configadapter.DeviceConfig, m *metrics.Metrics) func(string, []byte) {
	return func(topic string, payload []byte) {
		if len(payload) == 0 {
			slog.Debug("Message ignored, no payload", "topic", topic)
			return
		}
		if topic == "homeassistant/status" {
			return
		}
		if len(topic) >= 6 && topic[:6] == "ring/" {
			var d dev.Device
			if payload[0] == '{' {
				if err := json.Unmarshal(payload, &d); err != nil {
					slog.Warn("JSON issue", "topic", topic, "err", err)
					return
				}
			}
			e := &ev.Event{
				Conn:   rabbitConn,
				Source: topic,
				Device: &d,
			}
			e.Run(dc)
			_ = m
			return
		}
		// other topics ignored
		_ = mqtt.NewClient
	}
}
