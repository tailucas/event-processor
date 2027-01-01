package main

import (
	"github.com/getsentry/sentry-go"
	"encoding/json"
	"log/slog"


	configadapter "github.com/tailucas/event-processor/adapter/config"
	"github.com/tailucas/event-processor/adapter/metrics"
	ev "github.com/tailucas/event-processor/domain/event"
	dev "github.com/tailucas/event-processor/domain/device"
	cfg "github.com/tailucas/event-processor/domain/config"
	amqp "github.com/rabbitmq/amqp091-go"
)

func makeMqttCallback(rabbitConn *amqp.Connection, dc *configadapter.DeviceConfig, m *metrics.Metrics, rd *dev.RingDiscovery) func(string, []byte, bool) {
	return func(topic string, payload []byte, retained bool) {
		if len(payload) == 0 {
			if len(topic) >= 14 && topic[:14] == "homeassistant/" {
				slog.Debug("Discovery entity removed", "topic", topic)
			} else {
				slog.Warn("Message ignored, no payload", "topic", topic)
			}
			return
		}
		if topic == "homeassistant/status" {
			return
		}
		if len(topic) >= 16 && topic[:16] == "homeassistant/" {
			if payload[0] == '{' {
				var ha cfg.HAConfig
				if err := json.Unmarshal(payload, &ha); err == nil {
					dc.PutHaConfig(ha)
				} else {
					slog.Warn("JSON issue", "topic", topic, "err", err)
				}
			}
			return
		}
		if len(topic) >= 5 && topic[:5] == "ring/" {
			rd.MarkRingInformation(topic, retained)
			var d dev.Device
			if payload[0] == '{' {
				if err := json.Unmarshal(payload, &d); err != nil {
					slog.Warn("JSON issue", "topic", topic, "err", err)
					sentry.CaptureException(err)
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
		slog.Debug("Topic not yet supported", "topic", topic)
	}
}
