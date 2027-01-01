package main

import (
	cfg "github.com/tailucas/event-processor/domain/config"
	"encoding/json"
	"log/slog"

	configadapter "github.com/tailucas/event-processor/adapter/config"
	"github.com/tailucas/event-processor/adapter/metrics"
	ev "github.com/tailucas/event-processor/domain/event"
	dev "github.com/tailucas/event-processor/domain/device"
	amqp "github.com/rabbitmq/amqp091-go"
)

func makeMqttCallback(rabbitConn *amqp.Connection, dc *configadapter.DeviceConfig, m *metrics.Metrics, rd *dev.RingDiscovery, devices *dev.DeviceState) func(string, []byte, bool) {
	dev.RingDeviceConfig = dc
	dev.RingDeviceState = devices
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
			var ha cfg.HAConfig
			if err := json.Unmarshal(payload, &ha); err == nil {
				dc.PutHaConfig(ha)
			} else {
				slog.Warn("JSON issue", "topic", topic, "err", err)
			}
			return
		}
		if len(topic) >= 5 && topic[:5] == "ring/" {
			rd.MarkRingInformation(topic, retained)
			var raw map[string]interface{}
			traceparent := ""
			baggage := ""
			if payload[0] == '{' {
				_ = json.Unmarshal(payload, &raw)
				if v, ok := raw["traceparent"].(string); ok { traceparent = v }
				if v, ok := raw["baggage"].(string); ok { baggage = v }
			}
			var ring dev.Ring
			if payload[0] == '{' {
				if err := json.Unmarshal(payload, &ring); err != nil {
					slog.Warn("JSON issue", "topic", topic, "err", err)
					return
				}
			} else {
				ring.SetMqttTopicWithPayload(topic, string(payload))
				if !isText(payload) {
					ring.SetBinaryPayload(payload)
				}
			}
			if err := ring.SetMqttTopic(topic); err != nil && payload[0] == '{' {
				// already set? For JSON path topic not set yet; set now
				_ = ring.SetMqttTopic(topic)
			}
			ring.ReportEvent()
			e := &ev.Event{
				Conn:        rabbitConn,
				Source:      topic,
				Device:      &ring,
				Traceparent: traceparent,
				Baggage:     baggage,
			}
			e.Run(dc)
			_ = m
			return
		}
		slog.Debug("Topic not yet supported", "topic", topic)
	}
}

func isText(payload []byte) bool {
	for _, b := range payload {
		u := int(b)
		if u < 0x09 || (u > 0x0D && u < 0x20) || u == 0x7F {
			return false
		}
	}
	return true
}
