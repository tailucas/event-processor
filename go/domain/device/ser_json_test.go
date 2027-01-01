package device

import (
	"encoding/json"

	"github.com/vmihailenco/msgpack/v5"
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

func TestRingSnapshotSerializesEventDetail(t *testing.T) {
	r := &Ring{}
	r.SetMqttTopic("ring/comp/camera/dev-1/snapshot/image", "payload")
	r.SetBinaryPayload([]byte{0xFF, 0xD8, 0xFF})
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["event_detail"] != "snapshot" {
		t.Fatalf("event_detail=%v", m["event_detail"])
	}
	if m["device_key"] != "dev-1" || m["device_type"] != "snapshot" {
		t.Fatalf("wire=%v", m)
	}
	if m["state"] != nil {
		t.Fatalf("state should be omitted: %v", m["state"])
	}
	mb, err := msgpack.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var mm map[string]interface{}
	if err := msgpack.Unmarshal(mb, &mm); err != nil {
		t.Fatal(err)
	}
	if mm["event_detail"] != "snapshot" {
		t.Fatalf("msgpack event_detail=%v", mm["event_detail"])
	}
}

func TestRingUndiscoveredDeviceLabelIsNull(t *testing.T) {
	r := &Ring{}
	r.SetMqttTopic("ring/loc/alarm/dev-1/status", "online")
	RingDeviceConfig = nil
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if v, ok := m["device_label"]; !ok || v != nil {
		t.Fatalf("device_label=%v (present=%v)", v, ok)
	}
	mb, err := msgpack.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var mm map[string]interface{}
	if err := msgpack.Unmarshal(mb, &mm); err != nil {
		t.Fatal(err)
	}
	if v, ok := mm["device_label"]; !ok || v != nil {
		t.Fatalf("msgpack device_label=%v (present=%v)", v, ok)
	}
}
