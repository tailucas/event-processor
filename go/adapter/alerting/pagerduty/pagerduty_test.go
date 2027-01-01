package pagerduty

import (
	"encoding/json"
	"testing"
)

func TestResolveOmitsPayload(t *testing.T) {
	ev := Event{RoutingKey: "rk", EventAction: "resolve", DedupKey: "dd"}
	b, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["payload"]; ok {
		t.Fatalf("payload should be omitted: %s", b)
	}
	if m["event_action"] != "resolve" || m["dedup_key"] != "dd" {
		t.Fatalf("unexpected body: %s", b)
	}
}

func TestTriggerIncludesPayload(t *testing.T) {
	ev := Event{RoutingKey: "rk", EventAction: "trigger", DedupKey: "dd", Payload: &Payload{Summary: "s", Source: "src", Severity: "critical"}}
	b, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["payload"] == nil || m["payload"].(map[string]interface{})["summary"] != "s" {
		t.Fatalf("unexpected body: %s", b)
	}
}
