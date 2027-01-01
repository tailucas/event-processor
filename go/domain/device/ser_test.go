package device

import (
	"testing"

	"github.com/vmihailenco/msgpack/v5"
)

func TestSer(t *testing.T) {
	r := &Ring{}
	r.SetMqttTopic("ring/loc/alarm/dev-1/status", "online")
	b, err := msgpack.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]interface{}
	if err := msgpack.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	t.Logf("msgpack map: %v", m)
	if m["device_key"] != "dev-1" {
		t.Fatalf("device_key=%v", m["device_key"])
	}
	if m["is_input"] != true {
		t.Fatalf("is_input=%v", m["is_input"])
	}
	if m["is_output"] != false {
		t.Fatalf("is_output=%v", m["is_output"])
	}
}
