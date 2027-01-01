package configadapter

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchInput(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]map[string]interface{}{{"device_key": "k1", "device_type": "detector", "device_enabled": true}})
	}))
	defer ts.Close()
	dc := New("127.0.0.1", ts.URL[len("http://127.0.0.1:"):])
	dc.HTTPClient = ts.Client()
	got, err := dc.FetchInputDeviceConfig("k1")
	if err != nil || got == nil || got.DeviceKey != "k1" {
		t.Fatalf("err=%v got=%+v", err, got)
	}
}
