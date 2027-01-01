package device

import (
	"testing"
	"time"
)

func deviceWith(label, location, deviceType string) *Device {
	d := &Device{}
	d.DeviceLabel = label
	d.Location = location
	d.DeviceType = deviceType
	return d
}

func TestDeviceKey(t *testing.T) {
	if got := deviceWith("front door", "Porch", "").GetDeviceKey(); got != "Porch Front Door" {
		t.Fatalf("got %s", got)
	}
	if got := deviceWith("front door", "", "").GetDeviceKey(); got != "front door" {
		t.Fatalf("got %s", got)
	}
	if got := deviceWith("", "Porch", "camera").GetDeviceKey(); got != "Porch Camera" {
		t.Fatalf("got %s", got)
	}
	d := &Device{}
	if got := d.GetDeviceKey(); got != "Null Base" {
		t.Fatalf("got %s", got)
	}
	// cached
	d2 := deviceWith("front door", "Porch", "")
	k1 := d2.GetDeviceKey()
	k2 := d2.GetDeviceKey()
	if k1 != k2 {
		t.Fatal("not cached")
	}
	d3 := deviceWith("front door", "Porch", "")
	d3.DeviceKey = "Custom Key"
	if got := d3.GetDeviceKey(); got != "Custom Key" {
		t.Fatalf("got %s", got)
	}
	// label fallback
	d4 := deviceWith("", "Porch", "camera")
	if got := d4.GetDeviceLabel(); got != d4.GetDeviceKey() {
		t.Fatalf("got %s", got)
	}
}

func TestDeviceTypeLegacyFallback(t *testing.T) {
	d := &Device{}
	d.Type = "camera"
	if got := d.GetDeviceType(); got != "camera" {
		t.Fatalf("got %s", got)
	}
}

func TestTypeEnumMappings(t *testing.T) {
	cases := []struct {
		in   string
		want Type
	}{
		{"", TypeBase},
		{"camera", TypeCamera},
		{"contact", TypeContact},
		{"vibration_detector", TypeDetector},
		{"smoke_detector", TypeDetector},
		{"meter", TypeMeter},
		{"sensor", TypeSensor},
	}
	for _, c := range cases {
		d := &Device{}
		d.Type = c.in
		if got := d.GetType(); got != c.want {
			t.Fatalf("in=%s got=%s want=%s", c.in, got, c.want)
		}
	}
	// unknown throws
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected panic")
			}
		}()
		d := &Device{}
		d.Type = "bogus"
		d.GetType()
	}()
}

func TestDeviceByTypeMapping(t *testing.T) {
	base := deviceWith("label", "loc", "")
	if base.GetDeviceByType() != Generic(base) {
		t.Fatal("base should same")
	}
	base.Type = "camera"
	if base.GetDeviceByType() == nil {
		t.Fatal("camera copy")
	}
	base.Type = "glass_detector"
	if base.GetDeviceByType() == nil {
		t.Fatal("detector")
	}
	base.Type = "sensor"
	if base.GetDeviceByType() != nil {
		t.Fatal("sensor null")
	}
	base.Type = "meter"
	if base.GetDeviceByType() != nil {
		t.Fatal("meter null")
	}
	// copies fields
	base2 := deviceWith("Doorbell", "Porch", "")
	base2.DeviceID = "id-1"
	base2.Type = "camera"
	cam := base2.GetDeviceByType()
	if cam.GetDeviceLabel() != "Doorbell" || cam.GetDeviceKey() != "Porch Doorbell" || cam.GetLocation() != "Porch" {
		t.Fatalf("copy=%+v", cam)
	}
}

func TestTimestampAndUptime(t *testing.T) {
	d := &Device{}
	before := time.Now().Add(-time.Second)
	ts := d.GetTimestamp()
	after := time.Now().Add(time.Second)
	if !ts.After(before) || !ts.Before(after) {
		t.Fatal("now")
	}
	d.Timestamp = int64Ptr(1700000000)
	if got := d.GetTimestamp(); !got.Equal(time.Unix(1700000000, 0)) {
		t.Fatalf("got %v", got)
	}
	if got := (&Device{}).GetUptimeSeconds(); got != 0 {
		t.Fatalf("got %d", got)
	}
	d2 := &Device{}
	d2.Timestamp = int64Ptr(1000)
	if got := d2.GetUptimeSeconds(); got != 0 {
		t.Fatalf("got %d", got)
	}
	d2.Uptime = intPtrDevice(100)
	if got := d2.GetUptimeSeconds(); got != 900 {
		t.Fatalf("got %d", got)
	}
}

func TestMessageTypeHeartbeat(t *testing.T) {
	d := &Device{}
	if d.IsHeartbeat() {
		t.Fatal("false")
	}
	d.MessageType = "heartbeat"
	if !d.IsHeartbeat() {
		t.Fatal("true")
	}
	d.MessageType = "HEARTBEAT"
	if !d.IsHeartbeat() {
		t.Fatal("true2")
	}
}

func TestUnsupportedOperations(t *testing.T) {
	d := &Device{}
	func() {
		defer func() { recover() }()
		d.WouldTriggerOutput(nil)
		t.Fatal("expected panic")
	}()
	func() {
		defer func() { recover() }()
		d.lastTriggered()
		t.Fatal("expected panic")
	}()
	func() {
		defer func() { recover() }()
		d.triggerGroup()
		t.Fatal("expected panic")
	}()
}

func TestImageDefensiveCopy(t *testing.T) {
	d := &Device{}
	d.Image = []byte{1, 2, 3}
	img := d.GetImage()
	if len(img) != 3 || img[0] != 1 {
		t.Fatal("copy")
	}
	img[0] = 99
	if d.GetImage()[0] != 1 {
		t.Fatal("not copied")
	}
	if (&Device{}).GetImage() != nil {
		t.Fatal("nil")
	}
}

func TestToString(t *testing.T) {
	d := deviceWith("label", "loc", "camera")
	if s := d.String(); !(contains(s, "label") && contains(s, "loc")) {
		t.Fatalf("s=%s", s)
	}
}

func int64Ptr(v int64) *int64 { return &v }
func intPtrDevice(v int) *int { return &v }
func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestGetDeviceByTypeReturnsConcreteTypes(t *testing.T) {
	d := &Device{DeviceLabel: "Kitchen Smoke", Type: "smoke_detector", State: "active"}
	typed := d.GetDeviceByType()
	det, ok := typed.(*Detector)
	if !ok {
		t.Fatalf("expected *Detector, got %T", typed)
	}
	if !det.WouldTriggerOutput(nil) || det.GetDeviceType() != "detector" {
		t.Fatalf("detector=%+v", det)
	}
	cam := (&Device{DeviceLabel: "Doorbell", Type: "camera", Image: []byte{1, 2}}).GetDeviceByType()
	camera, ok := cam.(*Camera)
	if !ok || !camera.CarriesEvent() || !camera.WouldTriggerOutput(nil) {
		t.Fatalf("camera=%T %+v", cam, cam)
	}
	if (&Device{Type: "sensor"}).GetDeviceByType() != nil || (&Device{Type: "meter"}).GetDeviceByType() != nil {
		t.Fatal("sensor/meter must map to nil")
	}
}
