package device

import (
	"testing"
)

func cameraWithImage(image []byte) *Camera {
	device := &Device{DeviceLabel: "doorbell", Location: "Porch", Image: image}
	return NewCamera(device)
}

func TestCamera(t *testing.T) {
	cam := cameraWithImage(nil)
	if cam.WouldTriggerOutput(nil) {
		t.Fatal("no image")
	}
	if cam.GetTriggerStateDescription() != "unspecified" {
		t.Fatalf("got %s", cam.GetTriggerStateDescription())
	}
	cam2 := cameraWithImage(make([]byte, 1024))
	if !cam2.WouldTriggerOutput(nil) {
		t.Fatal("image")
	}
	if cam2.GetTriggerStateDescription() != "1024 bytes of image data present" {
		t.Fatalf("got %s", cam2.GetTriggerStateDescription())
	}
	if !cameraWithImage(make([]byte, 16)).CarriesEvent() {
		t.Fatal("carries")
	}
	if cameraWithImage(nil).CarriesEvent() {
		t.Fatal("no carries")
	}
	cam3 := cameraWithImage(nil)
	if cam3.GetDeviceType() != "camera" || cam3.GetType() != TypeCamera || !cam3.IsOutput() || !cam3.IsInput() {
		t.Fatal("chars")
	}
	if cam3.String() != "Camera [doorbell]" {
		t.Fatalf("str=%s", cam3.String())
	}
}
