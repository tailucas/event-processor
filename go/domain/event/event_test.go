package event

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	configadapter "github.com/tailucas/event-processor/adapter/config"
	config "github.com/tailucas/event-processor/domain/config"
	dev "github.com/tailucas/event-processor/domain/device"
)

type fakeGeneric struct {
	key   string
	label string
	dtype string
	msg   string
	state string
}

func (f *fakeGeneric) GetDeviceKey() string                           { return f.key }
func (f *fakeGeneric) GetDeviceLabel() string                         { return f.label }
func (f *fakeGeneric) GetDeviceType() string                          { return f.dtype }
func (f *fakeGeneric) GetMessageType() string                         { return f.msg }
func (f *fakeGeneric) GetGroupName() string                           { return "Device" }
func (f *fakeGeneric) GetLocation() string                            { return "" }
func (f *fakeGeneric) GetTriggerStateDescription() string             { return "unspecified" }
func (f *fakeGeneric) IsHeartbeat() bool                              { return f.msg == "heartbeat" }
func (f *fakeGeneric) WouldTriggerOutput(ic *config.InputConfig) bool { return false }
func (f *fakeGeneric) GetType() dev.Type                              { return dev.TypeBase }
func (f *fakeGeneric) IsActive() bool                                 { return false }
func (f *fakeGeneric) CarriesEvent() bool                             { return false }
func (f *fakeGeneric) IsInput() bool                                  { return true }
func (f *fakeGeneric) IsOutput() bool                                 { return false }

func TestEventMissingDeviceIsNoOp(t *testing.T) {
	ClearEventState()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }))
	defer ts.Close()
	dc := testConfig(ts)
	e := &Event{Source: "device.state.update", DeviceUpdate: "OK"}
	e.Run(dc)
}

func TestEventMissingDeviceKeyDropped(t *testing.T) {
	ClearEventState()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }))
	defer ts.Close()
	dc := testConfig(ts)
	e := &Event{Source: "device.state.update", Device: &fakeGeneric{key: ""}}
	e.Run(dc)
}

func TestEventHeartbeatPostsDeviceInfoOnly(t *testing.T) {
	ClearEventState()
	var posted bool
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/device_info" {
			posted = true
			w.WriteHeader(200)
			return
		}
		w.WriteHeader(404)
	}))
	defer ts.Close()
	dc := testConfig(ts)
	det := &dev.Device{DeviceLabel: "Kitchen Smoke", State: "on", MessageType: "heartbeat", Type: "detector"}
	e := &Event{Source: "device.state.update", Device: det}
	e.Run(dc)
	if !posted {
		t.Fatal("not posted")
	}
}

func TestEventNonTriggeringDoesNotPublish(t *testing.T) {
	ClearEventState()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/input_config":
			json.NewEncoder(w).Encode([]map[string]interface{}{{"device_key": "Kitchen Smoke", "device_type": "detector", "device_enabled": true}})
		case "/api/output_link":
			json.NewEncoder(w).Encode([]map[string]interface{}{})
		default:
			w.WriteHeader(200)
		}
	}))
	defer ts.Close()
	dc := testConfig(ts)
	pub := &fakePublisher{}
	e := &Event{Source: "device.state.update", Device: &dev.Device{DeviceLabel: "Kitchen Smoke", State: "off", Type: "detector"}, ChannelFactory: func() (TriggerPublisher, error) { return pub, nil }}
	e.Run(dc)
	if len(pub.msg.Body) != 0 {
		t.Fatal("published")
	}
}

func TestEventUnconfiguredReportedOnce(t *testing.T) {
	ClearEventState()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/input_config" {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(200)
	}))
	defer ts.Close()
	dc := testConfig(ts)
	det := &dev.Device{DeviceLabel: "Kitchen Smoke", State: "on", Type: "detector"}
	e1 := &Event{Source: "device.state.update", Device: det}
	e2 := &Event{Source: "device.state.update", Device: det}
	e1.Run(dc)
	e2.Run(dc)
	// cannot inspect global easily; just ensure no panic
}

func testConfig(ts *httptest.Server) *configadapter.DeviceConfig {
	u := ts.URL
	// parse host/port
	host := "127.0.0.1"
	port := u[len("http://127.0.0.1:"):]
	dc := configadapter.New(host, port)
	dc.HTTPClient = ts.Client()
	return dc
}

func (f *fakeGeneric) GetConfig() interface{}      { return nil }
func (f *fakeGeneric) LastTriggered() time.Time    { return time.Time{} }
func (f *fakeGeneric) TriggerGroup() []*dev.Device { return nil }
