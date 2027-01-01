package event

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	configadapter "github.com/tailucas/event-processor/adapter/config"
	dev "github.com/tailucas/event-processor/domain/device"
)

func TestEventRunBasic(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/input_config":
			json.NewEncoder(w).Encode([]map[string]interface{}{{"device_key": "k1", "device_type": "detector", "device_enabled": true, "trigger_latch_duration": 10}})
		case "/api/output_link":
			json.NewEncoder(w).Encode([]map[string]interface{}{{"device_key": "out1", "device_type": "output", "device_enabled": true, "trigger_topic": "event.trigger.test"}})
		default:
			w.WriteHeader(200)
		}
	}))
	defer ts.Close()
	u, _ := url.Parse(ts.URL)
	dc := &configadapter.DeviceConfig{HTTPClient: ts.Client(), Host: u.Hostname(), Port: u.Port()}
	device := &dev.Device{DeviceKey: "k1", DeviceLabel: "Device", DeviceType: "detector", State: "active", Type: "detector"}
	e := &Event{Source: "ring/test", Device: device}
	e.Run(dc)
}
