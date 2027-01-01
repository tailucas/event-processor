package device

import (
	"testing"

	"github.com/vmihailenco/msgpack/v5"
)

func TestSerDevice(t *testing.T) {
	d := &Device{DeviceLabel: "front door", Location: "Porch", Type: "camera", Image: []byte{1, 2, 3}}
	b, err := msgpack.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]interface{}
	if err := msgpack.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	t.Logf("device map: %v", m)
	if m["device_key"] != "Porch Front Door" {
		t.Fatalf("device_key=%v", m["device_key"])
	}
	if m["device_label"] != "front door" {
		t.Fatalf("device_label=%v", m["device_label"])
	}
	if m["device_type"] != "camera" {
		t.Fatalf("device_type=%v", m["device_type"])
	}
	if m["is_input"] != true {
		t.Fatalf("is_input=%v", m["is_input"])
	}
	if m["is_output"] != false {
		t.Fatalf("is_output=%v", m["is_output"])
	}
	if img, ok := m["image"].([]byte); !ok || len(img) != 3 {
		t.Fatalf("image=%v", m["image"])
	}
}
