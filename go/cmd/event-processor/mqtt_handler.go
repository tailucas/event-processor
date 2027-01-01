package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"

	configadapter "github.com/tailucas/event-processor/adapter/config"
	"github.com/tailucas/event-processor/adapter/metrics"
	rabbitmq "github.com/tailucas/event-processor/adapter/rabbitmq"
	cfg "github.com/tailucas/event-processor/domain/config"
	dev "github.com/tailucas/event-processor/domain/device"
	ev "github.com/tailucas/event-processor/domain/event"
)

func makeMqttCallback(broker *rabbitmq.Broker, dc *configadapter.DeviceConfig, m *metrics.Metrics, rd *dev.RingDiscovery, devices *dev.DeviceState) func(string, []byte, bool) {
	dev.RingDeviceConfig = dc
	dev.RingDeviceState = devices
	channelFactory := func() (ev.TriggerPublisher, error) {
		if broker == nil {
			return nil, rabbitmq.ErrNotConnected
		}
		ch, err := broker.Channel()
		if err != nil {
			return nil, err
		}
		return ch, nil
	}
	return func(topic string, payload []byte, retained bool) {
		defer func() {
			if r := recover(); r != nil {
				if m != nil {
					m.PostMetric("error", nil, map[string]string{"class": "Mqtt", "exception": fmt.Sprint(r)})
				}
				sentry.CaptureException(fmt.Errorf("panic: %v", r))
				slog.Error("Mqtt handler panic", "topic", topic, "panic", r)
			}
		}()
		if len(payload) == 2 && string(payload) == "OK" {
			e := &ev.Event{Source: topic, DeviceUpdate: string(payload), InitTime: time.Now().UnixMilli()}
			e.Run(dc)
			return
		}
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
		if len(topic) >= 14 && topic[:14] == "homeassistant/" {
			var ha cfg.HAConfig
			if err := json.Unmarshal(payload, &ha); err == nil {
				dc.PutHaConfig(ha)
			} else {
				slog.Warn("JSON issue", "topic", topic, "err", err)
			}
			return
		}
		if len(topic) >= 5 && topic[:5] == "ring/" {
			slog.Debug("Ring payload", "topic", topic, "payload", payloadForLog(payload))
			rd.MarkRingInformation(topic, retained)
			var raw map[string]interface{}
			traceparent := ""
			baggage := ""
			if payload[0] == '{' {
				_ = json.Unmarshal(payload, &raw)
				if v, ok := raw["traceparent"].(string); ok {
					traceparent = v
				}
				if v, ok := raw["baggage"].(string); ok {
					baggage = v
				}
			}
			var ring dev.Ring
			if payload[0] == '{' {
				if err := json.Unmarshal(payload, &ring); err != nil {
					slog.Warn("JSON issue", "topic", topic, "err", err)
					return
				}
				if err := ring.SetMqttTopic(topic); err != nil {
					slog.Warn("JSON issue", "topic", topic, "err", err)
					return
				}
			} else {
				if err := ring.SetMqttTopicWithPayload(topic, string(payload)); err != nil {
					slog.Warn("JSON issue", "topic", topic, "err", err)
					return
				}
				if !isText(payload) {
					ring.SetBinaryPayload(payload)
				}
			}
			ring.ReportEvent()
			e := &ev.Event{
				ChannelFactory: channelFactory,
				Source:         topic,
				Device:         &ring,
				Traceparent:    traceparent,
				Baggage:        baggage,
				InitTime:       time.Now().UnixMilli(),
			}
			e.Run(dc)
			return
		}
		if strings.HasPrefix(topic, "meter/") || strings.HasPrefix(topic, "sensor/") {
			// parse JSON
			var root map[string]json.RawMessage
			if err := json.Unmarshal(payload, &root); err != nil {
				slog.Warn("JSON issue", "topic", topic, "err", err)
				return
			}
			traceparent := ""
			baggage := ""
			if v, ok := root["traceparent"]; ok {
				_ = json.Unmarshal(v, &traceparent)
			}
			if v, ok := root["baggage"]; ok {
				_ = json.Unmarshal(v, &baggage)
			}
			parts := strings.Split(topic, "/")
			if len(parts) < 2 {
				slog.Error("Topic not handled", "topic", topic)
				return
			}
			deviceType := capitalize(parts[0])
			location := capitalize(parts[1])
			if deviceType == "Sensor" {
				var common dev.Device
				if err := json.Unmarshal(payload, &common); err != nil {
					slog.Warn("JSON issue", "topic", topic, "err", err)
					return
				}
				common.Location = location
				for fieldName, node := range root {
					if len(fieldName) < 6 || fieldName[:6] != "input_" || fieldName == "input_location" {
						continue
					}
					var sensor dev.Sensor
					if err := json.Unmarshal(node, &sensor); err != nil {
						slog.Error("Deserialization failure", "topic", topic, "field_name", fieldName, "err", err)
						continue
					}
					sensor.UpdateFrom(&common)
					evEvent := &ev.Event{ChannelFactory: channelFactory, Source: topic, Device: sensor.Device.GetDeviceByType(), Traceparent: traceparent, Baggage: baggage, InitTime: time.Now().UnixMilli()}
					evEvent.Run(dc)
				}
				return
			}
			if deviceType == "Meter" {
				var meter dev.Meter
				if err := json.Unmarshal(payload, &meter); err != nil {
					slog.Warn("JSON issue", "topic", topic, "err", err)
					return
				}
				meter.Location = location
				evEvent := &ev.Event{ChannelFactory: channelFactory, Source: topic, Device: meter.Device.GetDeviceByType(), Traceparent: traceparent, Baggage: baggage, InitTime: time.Now().UnixMilli()}
				evEvent.Run(dc)
				return
			}
			slog.Warn("Unknown inferred device type", "topic", topic)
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

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func payloadForLog(payload []byte) string {
	if payload == nil {
		return "<nil>"
	}
	if len(payload) > 256 {
		return fmt.Sprintf("<%s, %d bytes>", dev.DetectPayloadType(payload), len(payload))
	}
	for _, b := range payload {
		u := int(b)
		if u < 0x09 || (u > 0x0D && u < 0x20) || u == 0x7F {
			return fmt.Sprintf("<%s, %d bytes>", dev.DetectPayloadType(payload), len(payload))
		}
	}
	return string(payload)
}
