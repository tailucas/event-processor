package device

import (
	"encoding/json"
	"testing"
)

func TestRingTopicParsing(t *testing.T) {
	r := &Ring{}
	if err := r.SetMqttTopic("ring/loc-1/camera/dev-1/status"); err != nil {
		t.Fatal(err)
	}
	if r.ComponentId != "loc-1" || r.ComponentName != "camera" || r.DeviceId != "dev-1" || r.UpdateType != "status" {
		t.Fatalf("parsed wrong: %+v", r)
	}
	if err := r.SetMqttTopicWithPayload("ring/loc-1/camera/dev-1/snapshot/image", "payload"); err != nil {
		t.Fatal(err)
	}
	if r.UpdateSubject != "snapshot" || r.UpdateType != "image" || !r.CarriesEvent() {
		t.Fatalf("image topic wrong: %+v", r)
	}
}

func TestRingDeviceStateRecord(t *testing.T) {
	ds := NewDeviceState()
	RingDeviceConfig = nil // no config server needed for basic record("127.0.0.1", "0")
	RingDeviceState = ds
	r := &Ring{BatteryLevel: intPtrRing(50), LastUpdate: "2026-01-01T00:00:00Z"}
	r.SetMqttTopic("ring/loc-1/camera/dev-1/status")
	r.State = "online"
	r.ReportEvent()
	if ds.Size() != 1 {
		t.Fatalf("size=%d", ds.Size())
	}
	devs := ds.GetDevices()
	if devs[0].DeviceKey != "dev-1" || devs[0].Availability != "online" {
		t.Fatalf("snapshot=%+v", devs[0])
	}
}

func intPtrRing(v int) *int { x := v; return &x }

func TestRingJSONToleratesNumericStringFields(t *testing.T) {
	payload := `{"auxBatteryLevel":100,"batteryLevel":90,"batteryStatus":"full","chirps":2,"wirelessSignal":-52,"brightness":3.5}`
	var r Ring
	if err := json.Unmarshal([]byte(payload), &r); err != nil {
		t.Fatal(err)
	}
	if r.AuxBatteryLevel != "100" {
		t.Fatalf("auxBatteryLevel=%q", r.AuxBatteryLevel)
	}
	if r.BatteryLevel == nil || *r.BatteryLevel != 90 {
		t.Fatalf("batteryLevel=%v", r.BatteryLevel)
	}
	if r.WirelessSignal == nil || *r.WirelessSignal != -52 {
		t.Fatalf("wirelessSignal=%v", r.WirelessSignal)
	}
	if r.Chirps != "2" || r.Brightness != 3.5 {
		t.Fatalf("chirps=%q brightness=%v", r.Chirps, r.Brightness)
	}
}
