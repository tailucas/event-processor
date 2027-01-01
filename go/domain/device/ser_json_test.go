package device

import (
	"encoding/json"
	"testing"
)

func TestSerJSON(t *testing.T) {
	d := &Device{DeviceLabel: "front door", Location: "Porch", Type: "camera", Image: []byte{1, 2, 3}}
	b, _ := json.Marshal(d)
	var m map[string]interface{}
	json.Unmarshal(b, &m)
	t.Logf("device json: %s", string(b))
	if m["device_key"] != "Porch Front Door" {
		t.Fatalf("device_key=%v", m["device_key"])
	}
	if m["is_input"] != true {
		t.Fatalf("is_input=%v", m["is_input"])
	}
	if m["is_output"] != false {
		t.Fatalf("is_output=%v", m["is_output"])
	}

	r := &Ring{}
	r.SetMqttTopic("ring/loc/alarm/dev-1/status", "online")
	b2, _ := json.Marshal(r)
	var m2 map[string]interface{}
	json.Unmarshal(b2, &m2)
	t.Logf("ring json: %s", string(b2))
	if m2["device_key"] != "dev-1" {
		t.Fatalf("device_key=%v", m2["device_key"])
	}
	if m2["is_input"] != true {
		t.Fatalf("is_input=%v", m2["is_input"])
	}
	if m2["is_output"] != false {
		t.Fatalf("is_output=%v", m2["is_output"])
	}
}
