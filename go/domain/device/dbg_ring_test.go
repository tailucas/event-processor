package device

import "testing"

func TestDbgRingMismatch(t *testing.T) {
	provider2 := &mockHaProvider{cfg: haConfigWithIds("Other", []string{"device-999"})}
	RingDeviceConfig = provider2
	r37 := &Ring{}
	r37.SetMqttTopic("ring/component/alarm/device-123/status")
	t.Logf("config=%v label=%q desc=%q", r37.GetConfig(), r37.GetDeviceLabel(), r37.GetDeviceDescription())
}
