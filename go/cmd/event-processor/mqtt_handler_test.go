package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	configadapter "github.com/tailucas/event-processor/adapter/config"
	"github.com/tailucas/event-processor/adapter/metrics"
	dev "github.com/tailucas/event-processor/domain/device"
)

func TestMqttHandlerHaAndRing(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer ts.Close()
	dc := configadapter.New("127.0.0.1", ts.URL[len("http://127.0.0.1:"):])
	dc.HTTPClient = ts.Client()
	devices := dev.NewDeviceState()
	rd := dev.NewRingDiscovery()
	m := metrics.New("test", "device")
	cb := makeMqttCallback(nil, dc, m, rd, devices)

	// HA config
	ha := `{"device":{"ids":["device-123"],"name":"Front Door","mf":"Ring","mdl":"Alarm"}}`
	cb("homeassistant/device/registry", []byte(ha), false)
	if dc.GetHaConfig("device-123") == nil {
		t.Fatal("ha config not stored")
	}

	// Ring message
	ring := `{"batteryLevel":90}`
	cb("ring/location/alarm/device-123/status", []byte(ring), false)
	if devices.Size() != 1 {
		t.Fatalf("size=%d", devices.Size())
	}
	if !rd.IsInformationSeen() {
		t.Fatal("ring discovery not marked")
	}
	_ = json.Marshal
}
