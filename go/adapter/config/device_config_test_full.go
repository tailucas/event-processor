package configadapter

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDeviceConfigParity(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/input_config":
			if r.URL.Query().Get("device_key") == "K1" && r.URL.Query().Get("device_key") != "Kitchen Smoke" {
				w.WriteHeader(404)
				w.Write([]byte(`{"detail":"not found"}`))
				return
			}
			if r.URL.Query().Get("device_key") == "Kitchen Smoke" {
				json.NewEncoder(w).Encode([]map[string]interface{}{{"device_key": "Kitchen Smoke", "device_type": "detector", "device_enabled": true}})
				return
			}
			// multiple
			json.NewEncoder(w).Encode([]map[string]interface{}{{"device_key": "K1"}, {"device_key": "K1"}})
		case "/api/output_link":
			json.NewEncoder(w).Encode([]map[string]interface{}{{"device_key": "out-1", "device_type": "siren", "device_label": "Siren", "device_enabled": true}})
		default:
			w.WriteHeader(500)
			w.Write([]byte("boom"))
		}
	}))
	defer ts.Close()

	dc := New("127.0.0.1", ts.URL[len("http://127.0.0.1:"):])
	dc.HTTPClient = ts.Client()

	// fetch input
	cfg, err := dc.FetchInputDeviceConfig("Kitchen Smoke")
	if err != nil || cfg == nil || cfg.DeviceKey != "Kitchen Smoke" {
		t.Fatalf("err=%v cfg=%+v", err, cfg)
	}
	// target URL
	resp, _ := dc.HTTPClient.Get(dc.url("/api/input_config", "Kitchen Smoke"))
	if resp.Request.URL.String() != ts.URL+"/api/input_config?device_key=Kitchen+Smoke" {
		t.Fatalf("url=%s", resp.Request.URL.String())
	}
	// multiple items
	_, err = dc.FetchInputDeviceConfig("K1")
	// our adapter doesn't error on multiple? It returns first? Actually FetchInputDeviceConfig checks len !=1 and returns error.
	if err == nil {
		t.Fatal("expected error multiple")
	}
	// key mismatch
	ts2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]map[string]interface{}{{"device_key": "Other"}})
	}))
	defer ts2.Close()
	dc2 := New("127.0.0.1", ts2.URL[len("http://127.0.0.1:"):])
	dc2.HTTPClient = ts2.Client()
	_, err = dc2.FetchInputDeviceConfig("K1")
	if err == nil {
		t.Fatal("expected mismatch error")
	}
	// http error returns nil
	ts3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		w.Write([]byte(`{"detail":"not found"}`))
	}))
	defer ts3.Close()
	dc3 := New("127.0.0.1", ts3.URL[len("http://127.0.0.1:"):])
	dc3.HTTPClient = ts3.Client()
	cfg3, err := dc3.FetchInputDeviceConfig("K1")
	if err != nil || cfg3 != nil {
		t.Fatalf("err=%v cfg=%v", err, cfg3)
	}
	// non-json body
	ts4 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		w.Write([]byte("boom"))
	}))
	defer ts4.Close()
	dc4 := New("127.0.0.1", ts4.URL[len("http://127.0.0.1:"):])
	dc4.HTTPClient = ts4.Client()
	cfg4, err := dc4.FetchInputDeviceConfig("K1")
	if err != nil || cfg4 != nil {
		t.Fatalf("err=%v cfg=%v", err, cfg4)
	}
	// any successful status accepted? test 201
	ts5 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(201)
		json.NewEncoder(w).Encode([]map[string]interface{}{{"device_key": "K1", "device_type": "x", "device_enabled": true}})
	}))
	defer ts5.Close()
	dc5 := New("127.0.0.1", ts5.URL[len("http://127.0.0.1:"):])
	dc5.HTTPClient = ts5.Client()
	cfg5, err := dc5.FetchInputDeviceConfig("K1")
	if err != nil || cfg5 == nil {
		t.Fatalf("err=%v cfg=%v", err, cfg5)
	}
	// output link
	links, err := dc.FetchLinkedOutputs("Kitchen Smoke")
	if err != nil || len(links) != 1 || links[0].DeviceKey != "out-1" {
		t.Fatalf("links=%v err=%v", links, err)
	}
}
