package device

import (
	"testing"

	"github.com/vmihailenco/msgpack/v5"
)

func TestStateMsgpack(t *testing.T) {
	b, _ := msgpack.Marshal(map[string]interface{}{"timestamp": "t", "inputs": []map[string]interface{}{{"device_key": "k", "state": "active"}}, "traceparent": "tp"})
	var s State
	if err := msgpack.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	if len(s.GetInputs()) != 1 {
		t.Fatalf("inputs=%d", len(s.GetInputs()))
	}
	if s.GetTraceparent() != "tp" {
		t.Fatalf("tp=%s", s.GetTraceparent())
	}
}
