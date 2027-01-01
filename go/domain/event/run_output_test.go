package event

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/vmihailenco/msgpack/v5"

	amqp "github.com/rabbitmq/amqp091-go"

	configadapter "github.com/tailucas/event-processor/adapter/config"
	dev "github.com/tailucas/event-processor/domain/device"
)

func TestEventRunPropagatesTraceContext(t *testing.T) {
	ClearEventState()
	Configure("test_exchange", "30000")
	otel.SetTextMapPropagator(propagation.TraceContext{})
	otel.SetTracerProvider(sdktrace.NewTracerProvider())

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/input_config":
			json.NewEncoder(w).Encode([]map[string]interface{}{{"device_key": "Kitchen Smoke", "device_type": "detector", "device_enabled": true}})
		case "/api/output_link":
			json.NewEncoder(w).Encode([]map[string]interface{}{{"device_key": "out-1", "device_type": "SMS", "device_label": "SMS", "device_enabled": true}})
		default:
			w.WriteHeader(200)
		}
	}))
	defer ts.Close()
	u, _ := url.Parse(ts.URL)
	dc := configadapter.New(u.Hostname(), u.Port())
	dc.HTTPClient = ts.Client()

	pub := &fakePublisher{}
	det := dev.NewDetector(&dev.Device{DeviceLabel: "Kitchen Smoke", State: "on", Type: "detector"})
	e := &Event{
		Source:         "device.state.update",
		Device:         det,
		ChannelFactory: func() (TriggerPublisher, error) { return pub, nil },
	}
	e.Run(dc)
	if pub.exchange != "test_exchange" || pub.key != "event.trigger.sms" {
		t.Fatalf("exchange=%s key=%s", pub.exchange, pub.key)
	}
	if pub.msg.Expiration != "30000" {
		t.Fatalf("expiration=%s", pub.msg.Expiration)
	}
	var root map[string]interface{}
	if err := msgpack.Unmarshal(pub.msg.Body, &root); err != nil {
		t.Fatal(err)
	}
	if tp, _ := root["traceparent"].(string); tp == "" {
		t.Fatalf("missing traceparent: %v", root["traceparent"])
	}
	active := root["active_input"].(map[string]interface{})
	if active["device_key"] != "Kitchen Smoke" {
		t.Fatalf("active=%v", active)
	}
}

func TestEventRunImmediateLatchReturns(t *testing.T) {
	ClearEventState()
	Configure("test_exchange", "30000")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/input_config":
			json.NewEncoder(w).Encode([]map[string]interface{}{{"device_key": "Kitchen Smoke", "device_type": "detector", "device_enabled": true, "trigger_latch_duration": 60}})
		case "/api/output_link":
			json.NewEncoder(w).Encode([]map[string]interface{}{{"device_key": "out-1", "device_type": "SMS", "device_label": "SMS", "device_enabled": true}})
		default:
			w.WriteHeader(200)
		}
	}))
	defer ts.Close()
	u, _ := url.Parse(ts.URL)
	dc := configadapter.New(u.Hostname(), u.Port())
	dc.HTTPClient = ts.Client()
	pub := &fakePublisher{}
	mk := func() *Event {
		return &Event{
			Source:         "device.state.update",
			Device:         dev.NewDetector(&dev.Device{DeviceLabel: "Kitchen Smoke", State: "on", Type: "detector"}),
			ChannelFactory: func() (TriggerPublisher, error) { return pub, nil },
		}
	}
	mk().Run(dc)
	if len(pub.msg.Body) == 0 {
		t.Fatal("first should publish")
	}
	pub2 := &fakePublisher{}
	e2 := mk()
	e2.ChannelFactory = func() (TriggerPublisher, error) { return pub2, nil }
	e2.Run(dc)
	if len(pub2.msg.Body) != 0 {
		t.Fatal("second should be latched")
	}
	_ = amqp.Publishing{}
}
