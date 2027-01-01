package event

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/vmihailenco/msgpack/v5"

	amqp "github.com/rabbitmq/amqp091-go"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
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

// TriggerPublisher is the subset of an AMQP channel used to publish a requested trigger.
type TriggerPublisher interface {
	ExchangeDeclare(name, kind string, durable, autoDelete, internal, noWait bool, args amqp.Table) error
	Publish(exchange, key string, mandatory, immediate bool, msg amqp.Publishing) error
	Close() error
}

const SnapshotCommandSource = "telegram.snapshot"

// PublishRequestedTrigger publishes a trigger for one output (camera) on behalf of a request.
func PublishRequestedTrigger(ctx context.Context, pub TriggerPublisher, outputConfig *cfg.OutputConfig, requestedBy string) bool {
	if pub == nil || outputConfig == nil || exchangeName == "" {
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
	if err := pub.ExchangeDeclare(exchangeName, "direct", false, false, false, false, nil); err != nil {
		slog.Error("Cannot declare control exchange", "exchange", exchangeName, "err", err)
		return false
	}
	err = pub.Publish(exchangeName, routingKey, false, false, amqp.Publishing{
		ContentType: "application/x-msgpack",
		Body:        wire,
		Expiration:  expiration,
	})
	if err != nil {
		slog.Error("Cannot publish requested trigger", "routing_key", routingKey, "err", err)
		return false
	}
	span.SetAttributes(attribute.Int("payload_bytes", len(wire)), attribute.String("routing_key", routingKey))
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
	Conn           *amqp.Connection
	ChannelFactory func() (TriggerPublisher, error)
	Source         string
	Device         device.Generic
	DeviceUpdate   string
	InitTime       int64
	Traceparent    string
	Baggage        string
}
