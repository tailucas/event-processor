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

func TestMqttRingNonJSONPreservesState(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
	}))
	defer ts.Close()
	dc := configadapter.New("127.0.0.1", ts.URL[len("http://127.0.0.1:"):])
	dc.HTTPClient = ts.Client()
	devices := dev.NewDeviceState()
	rd := dev.NewRingDiscovery()
	m := metrics.New("test", "device")
	cb := makeMqttCallback(nil, dc, m, rd, devices)

	cb("ring/location/alarm/device-123/contact/state", []byte("ON"), false)
	if devices.Size() != 1 {
		t.Fatalf("size=%d", devices.Size())
	}
	snap := devices.GetDevices()[0]
	if snap.States["contact"] != "ON" {
		t.Fatalf("states=%v", snap.States)
	}
	if snap.Component != "alarm" || snap.LocationID != "location" {
		t.Fatalf("snap=%+v", snap)
	}
}

func TestMqttRingJSONEventDetailAndTraceContext(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
	}))
	defer ts.Close()
	dc := configadapter.New("127.0.0.1", ts.URL[len("http://127.0.0.1:"):])
	dc.HTTPClient = ts.Client()
	devices := dev.NewDeviceState()
	rd := dev.NewRingDiscovery()
	m := metrics.New("test", "device")
	cb := makeMqttCallback(nil, dc, m, rd, devices)

	payload := []byte(`{"batteryLevel":77,"traceparent":"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"}`)
	cb("ring/location/camera/device-123/snapshot/image", payload, false)
	devs := devices.GetDevices()
	if len(devs) != 1 {
		t.Fatalf("devs=%d", len(devs))
	}
	if devs[0].BatteryLevel == nil || *devs[0].BatteryLevel != 77 {
		t.Fatalf("snap=%+v", devs[0])
	}
}
