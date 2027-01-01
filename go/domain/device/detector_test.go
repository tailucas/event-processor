package device

import (
	"strings"
	"testing"
)

func detectorInState(state string) *Detector {
	device := &Device{DeviceLabel: "Kitchen Smoke", State: state}
	return NewDetector(device)
}

func TestDetector(t *testing.T) {
	for _, state := range []string{"active", "on", "triggered", "ACTIVE", "On", "TRIGGERED"} {
		det := detectorInState(state)
		if !det.WouldTriggerOutput(nil) {
			t.Fatalf("state=%s", state)
		}
		expected := "Kitchen Smoke is in an active state " + state
		if det.GetTriggerStateDescription() != expected {
			t.Fatalf("got %s", det.GetTriggerStateDescription())
		}
	}
	for _, state := range []string{"off", "idle", "clear", "inactive"} {
		if detectorInState(state).WouldTriggerOutput(nil) {
			t.Fatalf("state=%s", state)
		}
	}
	if detectorInState("").WouldTriggerOutput(nil) {
		t.Fatal("null")
	}
	det := detectorInState("")
	if det.GetDeviceType() != "detector" || det.GetType() != TypeDetector || det.IsOutput() || !det.IsInput() {
		t.Fatal("characteristics")
	}
	if det.String() != "Detector [Kitchen Smoke]" {
		t.Fatalf("str=%s", det.String())
	}
	_ = strings.ToLower
}
