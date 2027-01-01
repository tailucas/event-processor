package event

import (
	"context"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/vmihailenco/msgpack/v5"

	cfg "github.com/tailucas/event-processor/domain/config"
)

type fakePublisher struct {
	exchange string
	key      string
	msg      amqp.Publishing
}

func (f *fakePublisher) ExchangeDeclare(name, kind string, durable, autoDelete, internal, noWait bool, args amqp.Table) error {
	return nil
}
func (f *fakePublisher) Publish(exchange, key string, mandatory, immediate bool, msg amqp.Publishing) error {
	f.exchange = exchange
	f.key = key
	f.msg = msg
	return nil
}
func (f *fakePublisher) Close() error { return nil }

func cameraOutput() *cfg.OutputConfig {
	enabled := true
	return &cfg.OutputConfig{
		DeviceKey:     "Pool Camera",
		DeviceType:    "Camera",
		DeviceLabel:   "Pool Camera",
		TriggerTopic:  "event.trigger.snapshot",
		DeviceEnabled: &enabled,
	}
}

func TestPublishRequestedTriggerWireFormat(t *testing.T) {
	Configure("home_automation_control", "60000")
	pub := &fakePublisher{}
	if !PublishRequestedTrigger(context.Background(), pub, cameraOutput(), "Telegram /snapshot") {
		t.Fatal("expected true")
	}
	if pub.exchange != "home_automation_control" || pub.key != "event.trigger.snapshot" {
		t.Fatalf("exchange=%s key=%s", pub.exchange, pub.key)
	}
	var root map[string]interface{}
	if err := msgpack.Unmarshal(pub.msg.Body, &root); err != nil {
		t.Fatal(err)
	}
	ts, ok := root["timestamp"].(int64)
	if !ok {
		// msgpack may decode as uint64
		if u, ok2 := root["timestamp"].(uint64); ok2 {
			ts = int64(u)
		} else {
			t.Fatalf("timestamp type %T", root["timestamp"])
		}
	}
	if ts >= 10000000000 || ts <= 1600000000 {
		t.Fatalf("timestamp=%d", ts)
	}
	out := root["output_triggered"].(map[string]interface{})
	if out["device_key"] != "Pool Camera" {
		t.Fatalf("output=%v", out)
	}
	active := root["active_input"].(map[string]interface{})
	if active["device_label"] != "Telegram /snapshot" {
		t.Fatalf("active=%v", active)
	}
}

func TestPublishRequestedTriggerUnconfigured(t *testing.T) {
	Configure("", "60000")
	if PublishRequestedTrigger(context.Background(), nil, cameraOutput(), "Telegram /snapshot") {
		t.Fatal("expected false")
	}
}
