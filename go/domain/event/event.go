package event

import (
	"context"
	"github.com/vmihailenco/msgpack/v5"
	"fmt"
	"regexp"
	"strings"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"

	cfg "github.com/tailucas/event-processor/domain/config"
	device "github.com/tailucas/event-processor/domain/device"
)

var (
	exchangeName string
	expiration   string
	namePattern  = regexp.MustCompile(`\W`)
)

func Configure(exch, exp string) {
	exchangeName = exch
	expiration = exp
}

const SnapshotCommandSource = "telegram.snapshot"

// PublishRequestedTrigger publishes a trigger for one output (camera) on behalf of a request.
func PublishRequestedTrigger(conn *amqp.Connection, outputConfig *cfg.OutputConfig, requestedBy string) bool {
	if conn == nil || outputConfig == nil || exchangeName == "" {
		return false
	}
	outputDeviceKey := outputConfig.DeviceKey
	outputDeviceLabel := outputConfig.DeviceLabel
	if outputDeviceLabel == "" {
		outputDeviceLabel = outputDeviceKey
	}
	routingKey := outputConfig.TriggerTopic
	if routingKey == "" {
		routingKey = fmt.Sprintf("event.trigger.%s", strings.ReplaceAll(strings.ToLower(outputConfig.DeviceType), " ", "_"))
		routingKey = namePattern.ReplaceAllString(routingKey, "_")
	}
	routingKey = strings.ToLower(routingKey)

	ctx := context.Background()
	tracer := otel.Tracer("event-processor")
	ctx, span := tracer.Start(ctx, "event.trigger.output", trace.WithSpanKind(trace.SpanKindProducer))
	defer span.End()

	root := map[string]interface{}{}
	if requestedBy != "" {
		root["active_input"] = map[string]interface{}{
			"device_key":   SnapshotCommandSource,
			"device_label": requestedBy,
			"type":         "command",
		}
	}
	root["timestamp"] = time.Now().Unix()
	root["output_triggered"] = outputConfig

	carrier := make(map[string]string)
	otel.GetTextMapPropagator().Inject(ctx, mapSetter{carrier})
	for k, v := range carrier {
		root[k] = v
	}

	wire, err := msgpack.Marshal(root)
	if err != nil {
		return false
	}
	ch, err := conn.Channel()
	if err != nil {
		return false
	}
	defer ch.Close()
	if err := ch.ExchangeDeclare(exchangeName, "direct", false, false, false, false, nil); err != nil {
		// ignore if exists
	}
	err = ch.Publish(exchangeName, routingKey, false, false, amqp.Publishing{
		ContentType: "application/json",
		Body:        wire,
		Expiration:  expiration,
	})
	if err != nil {
		return false
	}
	_ = span
	return true
}

type mapSetter struct{ m map[string]string }

func (s mapSetter) Get(key string) string { return s.m[key] }
func (s mapSetter) Set(key, value string) { s.m[key] = value }
func (s mapSetter) Keys() []string {
	keys := make([]string, 0, len(s.m))
	for k := range s.m {
		keys = append(keys, k)
	}
	return keys
}

// Event represents a queued event.
type Event struct {
	Conn             *amqp.Connection
	Source           string
	Device           *device.Device
	DeviceUpdate     string
	InitTime         int64
	Traceparent      string
	Baggage          string
}
