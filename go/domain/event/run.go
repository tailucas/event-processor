package event

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/getsentry/sentry-go"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/vmihailenco/msgpack/v5"

	"github.com/tailucas/event-processor/adapter/config"
	"github.com/tailucas/event-processor/adapter/metrics"
	dev "github.com/tailucas/event-processor/domain/device"
)

type textMapCarrier map[string]string

func (c textMapCarrier) Get(key string) string { return c[key] }
func (c textMapCarrier) Set(key, value string) { c[key] = value }
func (c textMapCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	return keys
}

var (
	triggerLatchHistory    = dev.NewTriggerHistory()
	triggerMultiHistory    = dev.NewTriggerHistory()
	triggerOutputHistory   = dev.NewTriggerHistory()
	recentEscalations      = make(map[string]string)
	recentEscalationsMu    sync.Mutex
	unconfiguredDeviceKeys = make(map[string]bool)
	unconfiguredMu         sync.Mutex
	deviceLocksMu          sync.Mutex
	deviceLocks            = make(map[string]*sync.Mutex)
)

func lockDevice(deviceKey string) func() {
	deviceLocksMu.Lock()
	lock, ok := deviceLocks[deviceKey]
	if !ok {
		lock = &sync.Mutex{}
		deviceLocks[deviceKey] = lock
	}
	deviceLocksMu.Unlock()
	lock.Lock()
	return lock.Unlock
}

// ClearEventState resets process-global event state (tests).
func ClearEventState() {
	triggerLatchHistory = dev.NewTriggerHistory()
	triggerMultiHistory = dev.NewTriggerHistory()
	triggerOutputHistory = dev.NewTriggerHistory()
	unconfiguredMu.Lock()
	unconfiguredDeviceKeys = make(map[string]bool)
	unconfiguredMu.Unlock()
	recentEscalationsMu.Lock()
	recentEscalations = make(map[string]string)
	recentEscalationsMu.Unlock()
	deviceLocksMu.Lock()
	deviceLocks = make(map[string]*sync.Mutex)
	deviceLocksMu.Unlock()
}

func (e *Event) Run(dc *configadapter.DeviceConfig) {
	nowMs := time.Now().UnixMilli()
	if e.InitTime == 0 {
		e.InitTime = nowMs
	}
	if m := metrics.GetInstance(); m != nil {
		v := float64(nowMs - e.InitTime)
		m.PostMetric("event_queue_time", &v, nil)
	}
	recordEventQueueTime(float64(nowMs-e.InitTime) / 1000.0)
	defer func() {
		if r := recover(); r != nil {
			if m := metrics.GetInstance(); m != nil {
				m.PostMetric("error", nil, map[string]string{"class": "Event", "exception": fmt.Sprint(r)})
			}
			sentry.CaptureException(fmt.Errorf("panic: %v", r))
			slog.Error("Event issue", "source", e.Source, "panic", r)
		}
	}()
	if e.Device == nil {
		slog.Debug("Source posts no device details", "source", e.Source, "device_update", e.DeviceUpdate)
		return
	}
	deviceKey := e.Device.GetDeviceKey()
	if deviceKey == "" {
		slog.Error("No identifier for device", "source", e.Source, "device_type", e.Device.GetDeviceType())
		return
	}
	unlockDevice := lockDevice(deviceKey)
	defer unlockDevice()
	deviceLabel := e.Device.GetDeviceLabel()
	deviceType := e.Device.GetDeviceType()
	deviceDesc := deviceLabel
	if deviceDesc == "" {
		deviceDesc = deviceKey
	}
	metricTags := map[string]string{}
	if deviceType != "" {
		metricTags["input_type"] = deviceType
	}
	metricTags["input_label"] = deviceDesc
	slog.Debug("Device identity", "device_type", deviceType, "device_key", deviceKey, "device_label", deviceLabel)

	if m := metrics.GetInstance(); m != nil {
		m.PostMetric("event", nil, metricTags)
	}
	isHeartbeat := e.Device.IsHeartbeat() || strings.Contains(e.Source, ".heartbeat.")
	// heartbeat handling
	if isHeartbeat {
		slog.Debug("Heartbeat", "source", e.Source, "device_description", deviceDesc)
		if dc != nil {
			if err := dc.PostDeviceInfo(e.Device); err != nil {
				slog.Error("Cannot post device info", "device_key", deviceKey, "source", e.Source, "err", err)
				sentry.CaptureException(err)
			}
		}
		// Heartbeats carry current device state. If a Sensor reports inactive
		// and was previously triggering, reset trigger state and resolve escalation.
		if e.Device.GetType() == dev.TypeSensor {
			wasActivelyTriggering := triggerLatchHistory.GetTriggeredDuration(deviceKey) != nil
			if wasActivelyTriggering && !e.Device.IsActive() {
				slog.Info("Heartbeat indicates device is no longer active, resetting trigger state", "device_description", deviceDesc)
				triggerLatchHistory.UnTriggered(deviceKey)
				recentEscalationsMu.Lock()
				escalationKey := recentEscalations[deviceKey]
				delete(recentEscalations, deviceKey)
				recentEscalationsMu.Unlock()
				if escalationKey != "" && PagerDutyGlobal != nil && IsFeatureEnabled != nil && IsFeatureEnabled("pager-duty-tickets") {
					if _, err := PagerDutyGlobal.Resolve(context.Background(), escalationKey); err != nil {
						slog.Error("Cannot resolve PagerDuty incident from heartbeat", "err", err)
						sentry.CaptureException(err)
					}
				}
			}
		}
		if !carriesEvent(e.Device) {
			return
		}
	}

	// Phase 3 span: non-heartbeat events and heartbeats that also carry an event.
	eventCtx := context.Background()
	var runSpan trace.Span
	if !isHeartbeat || carriesEvent(e.Device) {
		if e.Traceparent != "" {
			carrier := map[string]string{"traceparent": e.Traceparent}
			if e.Baggage != "" {
				carrier["baggage"] = e.Baggage
			}
			eventCtx = otel.GetTextMapPropagator().Extract(eventCtx, textMapCarrier(carrier))
		}
		eventCtx, runSpan = otel.Tracer("event-processor").Start(eventCtx, "event.run", trace.WithSpanKind(trace.SpanKindConsumer))
		if runSpan != nil {
			runSpan.SetAttributes(attribute.String("source", e.Source))
			if e.Device != nil {
				runSpan.SetAttributes(attribute.String("device_key", e.Device.GetDeviceKey()))
				runSpan.SetAttributes(attribute.String("device_type", e.Device.GetDeviceType()))
				runSpan.SetAttributes(attribute.String("device_label", deviceDesc))
			}
			if e.Device != nil && carriesPictureSource(e.Source) {
				if requested := dev.PollSnapshot(e.Device.GetDeviceKey()); requested != nil {
					if sc := trace.SpanContextFromContext(requested); sc.IsValid() {
						runSpan.AddLink(trace.Link{SpanContext: sc})
					}
				}
			}
		}
	}
	defer func() {
		if runSpan != nil {
			runSpan.End()
		}
	}()
	if dc == nil {
		slog.Error("Cannot obtain device config provider")
		return
	}
	deviceConfig, err := dc.FetchInputDeviceConfig(deviceKey)
	if err != nil {
		if m := metrics.GetInstance(); m != nil {
			m.PostMetric("error", nil, map[string]string{"class": "Event", "exception": "IOException"})
		}
		sentry.CaptureException(err)
		slog.WarnContext(eventCtx, "Cannot fetch input configuration", "device_description", deviceDesc, "device_key", deviceKey, "source", e.Source, "err", err)
		return
	}
	if deviceConfig == nil {
		unconfiguredMu.Lock()
		first := !unconfiguredDeviceKeys[deviceKey]
		unconfiguredDeviceKeys[deviceKey] = true
		unconfiguredMu.Unlock()
		if first {
			slog.WarnContext(eventCtx, "Device has no input configuration", "device_description", deviceDesc, "device_key", deviceKey, "source", e.Source)
		} else {
			slog.DebugContext(eventCtx, "Device has no input configuration", "device_description", deviceDesc, "device_key", deviceKey, "source", e.Source)
		}
		sentry.CaptureMessage("Device has no input configuration")
		return
	}
	if !e.Device.WouldTriggerOutput(deviceConfig) {
		triggerLatchHistory.UnTriggered(deviceKey)
		recentEscalationsMu.Lock()
		escalationKey := recentEscalations[deviceKey]
		delete(recentEscalations, deviceKey)
		recentEscalationsMu.Unlock()
		if escalationKey != "" {
			slog.Info("Device no longer requires escalation", "device_description", deviceDesc)
			if PagerDutyGlobal != nil && IsFeatureEnabled != nil && IsFeatureEnabled("pager-duty-tickets") {
				if _, err := PagerDutyGlobal.Resolve(context.Background(), escalationKey); err != nil {
					slog.Error("Cannot update PagerDuty", "err", err)
					sentry.CaptureException(err)
				}
			}
		}
		slog.Debug("Device does not trigger any outputs based on current configuration or state", "device_description", deviceDesc)
		return
	}

	// rate limit 1 - trigger latch
	triggerMultiHistory.Triggered(deviceKey)
	secondsSinceLast := triggerLatchHistory.SecondsSinceLastTriggered(deviceKey)
	if secondsSinceLast != nil && deviceConfig.TriggerLatchDuration != nil {
		if triggerLatchHistory.TriggeredWithin(deviceKey, *deviceConfig.TriggerLatchDuration) {
			msg := "Device has been triggered already within the latch duration"
			if deviceConfig.IsDeviceEnabled() {
				slog.Info(msg, "device_description", deviceDesc, "trigger_latch_duration", *deviceConfig.TriggerLatchDuration)
			} else {
				slog.Debug(msg, "device_description", deviceDesc, "trigger_latch_duration", *deviceConfig.TriggerLatchDuration)
			}
			return
		}
	}
	// rate limit 2 - multi trigger
	if deviceConfig.MultiTriggerRate != nil && deviceConfig.MultiTriggerInterval != nil {
		if !triggerMultiHistory.IsMultiTriggered(deviceKey, *deviceConfig.MultiTriggerRate, *deviceConfig.MultiTriggerInterval) {
			msg := "Device has not yet triggered the required times within the interval"
			if deviceConfig.IsDeviceEnabled() {
				slog.Info(msg, "device_description", deviceDesc, "multi_trigger_rate", *deviceConfig.MultiTriggerRate, "multi_trigger_interval", *deviceConfig.MultiTriggerInterval)
			} else {
				slog.Debug(msg, "device_description", deviceDesc, "multi_trigger_rate", *deviceConfig.MultiTriggerRate, "multi_trigger_interval", *deviceConfig.MultiTriggerInterval)
			}
			return
		}
	}
	triggerLatchHistory.Triggered(deviceKey)
	if !deviceConfig.IsDeviceEnabled() {
		slog.Warn("Device is disabled but would otherwise trigger outputs", "device_description", deviceDesc, "trigger_state", e.Device.GetTriggerStateDescription())
		return
	}
	triggeredDuration := triggerLatchHistory.GetTriggeredDuration(deviceKey)
	if triggeredDuration != nil {
		if m := metrics.GetInstance(); m != nil {
			v := float64(*triggeredDuration)
			m.PostMetric("triggered_duration", &v, metricTags)
		}
	}
	if triggeredDuration == nil {
		v := int64(0)
		triggeredDuration = &v
	}

	linkedOutputs, err := dc.FetchLinkedOutputs(deviceKey)
	if err != nil || linkedOutputs == nil || len(linkedOutputs) == 0 {
		// An active input with no linked output is a normal configuration (for
		// example a sensor that only feeds Home Assistant), not a warning.
		slog.DebugContext(eventCtx, "No output links found for active device", "device_description", deviceDesc)
		if err != nil {
			sentry.CaptureException(err)
		}
		return
	}
	slog.InfoContext(eventCtx, "Device is linked to outputs", "device_description", deviceDesc, "output_count", len(linkedOutputs))

	// publish to each output
	if e.ChannelFactory != nil || e.Conn != nil {
		var ch TriggerPublisher
		var err error
		if e.ChannelFactory != nil {
			ch, err = e.ChannelFactory()
		} else if e.Conn != nil {
			c, e2 := e.Conn.Channel()
			ch, err = c, e2
		}
		if err != nil || ch == nil {
			slog.Error("Cannot open output channel", "device_description", deviceDesc, "source", e.Source, "err", err)
			if m := metrics.GetInstance(); m != nil {
				m.PostMetric("error", nil, map[string]string{"class": "Event", "exception": "IOException"})
			}
			if err != nil {
				sentry.CaptureException(err)
			}
			return
		}
		defer ch.Close()
		if err := ch.ExchangeDeclare(exchangeName, "direct", false, false, false, false, nil); err != nil {
			slog.Error("Cannot declare control exchange", "exchange", exchangeName, "err", err)
			if m := metrics.GetInstance(); m != nil {
				m.PostMetric("error", nil, map[string]string{"class": "Event", "exception": "IOException"})
			}
			sentry.CaptureException(err)
			return
		}
		unixTime := time.Now().Unix()
		for _, output := range linkedOutputs {
			if !output.IsDeviceEnabled() {
				slog.Warn("Device does not trigger output because output is not enabled", "device_description", deviceDesc, "output_device", output.DeviceLabel)
				continue
			}
			if output.TriggerInterval != nil && triggerOutputHistory.TriggeredWithin(output.DeviceKey, *output.TriggerInterval) {
				slog.Warn("Output device has been triggered already within the trigger interval", "output_device", output.DeviceLabel, "trigger_interval", *output.TriggerInterval)
				continue
			}
			outputCtx, outputSpan := otel.Tracer("event-processor").Start(eventCtx, "event.trigger.output", trace.WithSpanKind(trace.SpanKindProducer))
			root := map[string]interface{}{
				"timestamp":        unixTime,
				"active_input":     e.Device,
				"output_triggered": output,
			}
			propagationCarrier := make(map[string]string)
			otel.GetTextMapPropagator().Inject(outputCtx, textMapCarrier(propagationCarrier))
			for k, v := range propagationCarrier {
				root[k] = v
			}
			wire, marshalErr := msgpack.Marshal(root)
			if marshalErr != nil {
				outputSpan.RecordError(marshalErr)
				outputSpan.SetStatus(codes.Error, marshalErr.Error())
				outputSpan.End()
				slog.Warn("Cannot marshal output trigger", "err", marshalErr)
				continue
			}
			routingKey := output.TriggerTopic
			if routingKey == "" {
				suffix := namePattern.ReplaceAllString(strings.ReplaceAll(strings.ToLower(output.DeviceType), " ", "_"), "_")
				if suffix == "" {
					outputSpan.RecordError(fmt.Errorf("invalid topic suffix for %q", output.DeviceType))
					outputSpan.SetStatus(codes.Error, "invalid topic suffix")
					outputSpan.End()
					slog.Warn("Device maps to invalid command topic suffix", "input_device", deviceDesc, "output_type", output.DeviceType)
					continue
				}
				routingKey = "event.trigger." + suffix
				slog.Warn("Device has no configured message topic; using derived topic", "device_description", deviceDesc, "topic", routingKey)
			}
			routingKey = strings.ToLower(routingKey)
			err = ch.Publish(exchangeName, routingKey, false, false, amqp.Publishing{
				ContentType: "application/x-msgpack",
				Body:        wire,
				Expiration:  expiration,
			})
			if err != nil {
				outputSpan.RecordError(err)
				outputSpan.SetStatus(codes.Error, err.Error())
				slog.Error("Output trigger failure", "input_device", deviceDesc, "output_device", output.DeviceLabel, "routing_key", routingKey, "err", err)
				if m := metrics.GetInstance(); m != nil {
					m.PostMetric("error", nil, map[string]string{"class": "Event", "exception": "IOException"})
				}
				sentry.CaptureException(err)
			} else {
				triggerOutputHistory.Triggered(output.DeviceKey)
				recordEventTriggered(outputCtx, output.DeviceType, output.GetDeviceLabel(), routingKey)
				slog.InfoContext(outputCtx, "Input triggers output", "input_device", deviceDesc, "output_device", output.DeviceLabel, "routing_key", routingKey, "payload_bytes", len(wire))
				if m := metrics.GetInstance(); m != nil {
					outTags := map[string]string{"output_type": output.DeviceType, "output_label": output.DeviceLabel}
					for k, v := range metricTags {
						outTags[k] = v
					}
					m.PostMetric(routingKey, nil, outTags)
					outTags["destination"] = routingKey
					m.PostMetric("triggered", nil, outTags)
				}
			}
			outputSpan.End()
		}
	}

	// escalation
	if deviceConfig.ActivationEscalation != nil {
		if triggerLatchHistory.IsTriggeredFor(deviceKey, *deviceConfig.ActivationEscalation) {
			recentEscalationsMu.Lock()
			_, already := recentEscalations[deviceKey]
			recentEscalationsMu.Unlock()
			if !already {
				slog.Warn("Device has been triggered beyond escalation threshold, requires escalation", "device_description", deviceDesc, "activation_escalation", *deviceConfig.ActivationEscalation)
				dupeKey := AppNameGlobal + "-" + deviceKey
				if PagerDutyGlobal != nil && IsFeatureEnabled != nil && IsFeatureEnabled("pager-duty-tickets") {
					if _, err := PagerDutyGlobal.Trigger(context.Background(), dupeKey, deviceDesc+" escalation", DeviceNameGlobal, "critical"); err != nil {
						slog.Error("Cannot update PagerDuty", "err", err)
						sentry.CaptureException(err)
					}
				}
				recentEscalationsMu.Lock()
				recentEscalations[deviceKey] = dupeKey
				recentEscalationsMu.Unlock()
			}
		}
	}
}

func carriesEvent(d dev.Generic) bool {
	if devv, ok := d.(*dev.Device); ok && devv.GetType() == dev.TypeCamera {
		return len(devv.Image) > 0
	}
	return d.CarriesEvent()
}

func carriesPictureSource(source string) bool {
	return source != "" && (strings.HasSuffix(source, "/snapshot/image") || strings.HasSuffix(source, ".snapshot-processor.image"))
}
