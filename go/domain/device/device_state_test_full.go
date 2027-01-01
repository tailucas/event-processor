package device

import "testing"

func TestDeviceStateJavaParity(t *testing.T) {
	ds := NewDeviceState()
	ds.RecordRing(&Ring{ /* status */ MqttTopic: "", DeviceId: "device-1", ComponentName: "alarm", ComponentId: "location", State: "online", UpdateType: "status"})
	// Set topic properly
	r := &Ring{}
	r.SetMqttTopic("ring/location/alarm/device-1/status", "online")
	ds.RecordRing(r)

	info := &Ring{}
	info.SetMqttTopic("ring/location/alarm/device-1/info/state", "")
	info.BatteryLevel = intPtr(90)
	info.BatteryStatus = "full"
	info.TamperStatus = "ok"
	ds.RecordRing(info)

	batt := &Ring{}
	batt.SetMqttTopic("ring/location/alarm/device-1/battery/attributes", "")
	batt.BatteryLevel = intPtr(80)
	ds.RecordRing(batt)

	contact := &Ring{}
	contact.SetMqttTopic("ring/location/alarm/device-1/contact/state", "OFF")
	ds.RecordRing(contact)

	devs := ds.GetDevices()
	if len(devs) != 1 {
		t.Fatalf("len=%d", len(devs))
	}
	s := devs[0]
	if s.DeviceKey != "device-1" || s.Component != "alarm" || s.BatteryLevel == nil || *s.BatteryLevel != 80 || s.BatteryStatus != "full" || s.TamperStatus != "ok" || s.Availability != "online" {
		t.Fatalf("snapshot=%+v", s)
	}
	if s.States["contact"] != "OFF" {
		t.Fatalf("states=%v", s.States)
	}
	if s.LastSeen == "" {
		t.Fatal("lastSeen")
	}

	// label fallback
	ds2 := NewDeviceState()
	r2 := &Ring{}
	r2.SetMqttTopic("ring/location/alarm/device-2/status", "online")
	ds2.RecordRing(r2)
	if ds2.GetDevices()[0].Label != "device-2" {
		t.Fatalf("label=%s", ds2.GetDevices()[0].Label)
	}
	if ds2.GetDevices()[0].Model != "" {
		t.Fatalf("model=%s", ds2.GetDevices()[0].Model)
	}

	// ordering
	ds3 := NewDeviceState()
	r3a := &Ring{}
	r3a.SetMqttTopic("ring/location/alarm/b-device/status", "online")
	ds3.RecordRing(r3a)
	r3b := &Ring{}
	r3b.SetMqttTopic("ring/location/alarm/a-device/status", "online")
	ds3.RecordRing(r3b)
	if ds3.GetDevices()[0].Label != "a-device" || ds3.GetDevices()[1].Label != "b-device" {
		t.Fatalf("order=%v", ds3.GetDevices())
	}

	// binary payload not state
	ds4 := NewDeviceState()
	img := &Ring{}
	img.SetMqttTopic("ring/location/camera/camera-1/snapshot/image", "xxxx")
	ds4.RecordRing(img)
	if len(ds4.GetDevices()[0].States) != 0 {
		t.Fatalf("states=%v", ds4.GetDevices()[0].States)
	}

	// no key ignored
	ds5 := NewDeviceState()
	ds5.RecordRing(nil)
	ds5.RecordRing(&Ring{})
	if ds5.Size() != 0 {
		t.Fatalf("size=%d", ds5.Size())
	}

	// every domain
	ds6 := NewDeviceState()
	c := &Ring{}
	c.SetMqttTopic("ring/location/camera/camera-1/status", "online")
	ds6.RecordRing(c)
	ch := &Ring{}
	ch.SetMqttTopic("ring/location/chime/chime-1/status", "online")
	ds6.RecordRing(ch)
	if ds6.Size() != 2 {
		t.Fatalf("size=%d", ds6.Size())
	}
}

func intPtr(v int) *int { x := v; return &x }
