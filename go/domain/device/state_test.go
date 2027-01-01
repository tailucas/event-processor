package device

import "testing"

func TestDeviceStateMerge(t *testing.T) {
	ds := NewDeviceState()
	v := 50
	ds.MergeSnapshot(DeviceSnapshot{DeviceKey: "k1", Label: "Cam", BatteryLevel: &v})
	ds.MergeSnapshot(DeviceSnapshot{DeviceKey: "k1", Availability: "online"})
	devs := ds.GetDevices()
	if len(devs) != 1 {
		t.Fatalf("len=%d", len(devs))
	}
	if devs[0].Label != "Cam" || devs[0].Availability != "online" || *devs[0].BatteryLevel != 50 {
		t.Fatalf("merge failed: %+v", devs[0])
	}
	if ds.Size() != 1 {
		t.Fatal("size")
	}
	ds.Reset()
	if ds.Size() != 0 {
		t.Fatal("reset")
	}
}
