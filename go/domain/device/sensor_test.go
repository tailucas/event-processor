package device

import (
	"testing"
)

func TestSensor(t *testing.T) {
	sensor := &Sensor{}
	if sensor.IsActive() {
		t.Fatal("null")
	}
	f := false
	sensor.Active = &f
	if sensor.IsActive() {
		t.Fatal("false")
	}
	tr := true
	sensor.Active = &tr
	if !sensor.IsActive() {
		t.Fatal("true")
	}

	device := &Device{DeviceID: "id-9", Location: "garage", Timestamp: int64Ptr(1700000000), Uptime: intPtr(60), Type: "sensor"}
	sensor2 := &Sensor{InputLabel: "temperature"}
	sensor2.UpdateFrom(device)
	if sensor2.DeviceID != "id-9" || sensor2.Location != "garage" || sensor2.GetDeviceKey() != "Garage Temperature" {
		t.Fatalf("update=%+v", sensor2)
	}
	if sensor2.Timestamp == nil || *sensor2.Timestamp != 1700000000 {
		t.Fatalf("ts=%v", sensor2.Timestamp)
	}
	if sensor2.Uptime == nil || *sensor2.Uptime != 60 {
		t.Fatalf("uptime=%v", sensor2.Uptime)
	}
	if sensor2.Type != "sensor" {
		t.Fatalf("type=%s", sensor2.Type)
	}

	device2 := &Device{InputLocation: "shed"}
	sensor3 := &Sensor{InputLabel: "humidity"}
	sensor3.UpdateFrom(device2)
	if sensor3.Location != "shed" || sensor3.GetDeviceKey() != "Shed Humidity" {
		t.Fatalf("fallback=%+v", sensor3)
	}

	device3 := &Device{Location: "garage", Timestamp: int64Ptr(1700000000), Uptime: intPtr(60), Type: "sensor", MessageType: "heartbeat"}
	sensor4 := &Sensor{InputLabel: "temperature"}
	sensor4.UpdateFrom(device3)
	if sensor4.MessageType != "heartbeat" || !sensor4.IsHeartbeat() {
		t.Fatalf("msg=%s", sensor4.MessageType)
	}

	sensor5 := &Sensor{Device: Device{SampleValue: float64Ptr(25.5)}, InputLabel: "temperature", NormalValue: intPtr(20)}
	tr2 := true
	sensor5.Active = &tr2
	if !sensor5.WouldTriggerOutput(nil) {
		t.Fatal("trigger")
	}
	if sensor5.GetTriggerStateDescription() != "temperature sample value 25.5 outside normal value 20" {
		t.Fatalf("desc=%s", sensor5.GetTriggerStateDescription())
	}
	f2 := false
	sensor5.Active = &f2
	if sensor5.WouldTriggerOutput(nil) {
		t.Fatal("inactive")
	}
}

func float64Ptr(v float64) *float64 { return &v }
