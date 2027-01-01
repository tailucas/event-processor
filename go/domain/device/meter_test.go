package device

import (
	"encoding/json"
	"testing"

	config "github.com/tailucas/event-processor/domain/config"
)

type mockMeterConfigProvider struct {
	cfg *config.MeterConfig
	err error
}

func (m *mockMeterConfigProvider) GetHaConfig(deviceID string) *config.HAConfig { return nil }
func (m *mockMeterConfigProvider) FetchMeterConfig(deviceKey string) (*config.MeterConfig, error) {
	return m.cfg, m.err
}

func meterConfigFromJSON(t *testing.T, jsonStr string) *config.MeterConfig {
	t.Helper()
	var mc config.MeterConfig
	if err := json.Unmarshal([]byte(jsonStr), &mc); err != nil {
		t.Fatal(err)
	}
	return &mc
}

func TestMeter(t *testing.T) {
	deviceKey := "Water Meter"
	meter := &Meter{}
	meter.DeviceKey = deviceKey
	reg := 50
	meter.RegisterReading = &reg

	// below low limit
	provider := &mockMeterConfigProvider{cfg: meterConfigFromJSON(t, `{"meter_low_limit":100}`)}
	RingDeviceConfig = provider
	if !meter.WouldTriggerOutput(nil) {
		t.Fatal("below")
	}
	if meter.GetTriggerStateDescription() != "register value 50 is below the configured limit of 100" {
		t.Fatalf("desc=%s", meter.GetTriggerStateDescription())
	}

	// above high limit
	provider.cfg = meterConfigFromJSON(t, `{"meter_high_limit":40}`)
	if !meter.WouldTriggerOutput(nil) {
		t.Fatal("above")
	}
	if meter.GetTriggerStateDescription() != "register value 50 is above the configured limit of 40" {
		t.Fatalf("desc=%s", meter.GetTriggerStateDescription())
	}

	// within limits
	provider.cfg = meterConfigFromJSON(t, `{"meter_low_limit":10,"meter_high_limit":100}`)
	if meter.WouldTriggerOutput(nil) {
		t.Fatal("within")
	}

	// no limits
	provider.cfg = meterConfigFromJSON(t, `{}`)
	if meter.WouldTriggerOutput(nil) {
		t.Fatal("no limits")
	}

	// fetch error
	provider.err = &json.UnsupportedTypeError{}
	if meter.WouldTriggerOutput(nil) {
		t.Fatal("error should false")
	}
	provider.err = nil
}
