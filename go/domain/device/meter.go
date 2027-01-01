package device

import (
	"fmt"

	"github.com/tailucas/event-processor/domain/config"
)

type Meter struct {
	Device
	LastMinuteMetered *int     `json:"last_minute_metered" msgpack:"last_minute_metered"`
	LastMeteredMinute *float64 `json:"last_metered_minute" msgpack:"last_metered_minute"`
	LastSampleValue   *int     `json:"last_sample_value" msgpack:"last_sample_value"`
	PulseDiscards     *int     `json:"pulse_discards" msgpack:"pulse_discards"`
	RegisterReading   *int     `json:"register_reading" msgpack:"register_reading"`
}

func (m *Meter) GetDeviceType() string { return "meter" }
func (m *Meter) GetType() Type         { return TypeMeter }
func (m *Meter) IsActive() bool        { return false }
func (m *Meter) WouldTriggerOutput(ic *config.InputConfig) bool {
	if RingDeviceConfig == nil {
		return false
	}
	mc, err := RingDeviceConfig.FetchMeterConfig(m.GetDeviceKey())
	if err != nil || mc == nil {
		return false
	}
	if mc.MeterLowLimit != nil && m.RegisterReading != nil && *m.RegisterReading < *mc.MeterLowLimit {
		m.TriggerStateDescription = fmt.Sprintf("register value %d is below the configured limit of %d", *m.RegisterReading, *mc.MeterLowLimit)
		return true
	}
	if mc.MeterHighLimit != nil && m.RegisterReading != nil && *m.RegisterReading > *mc.MeterHighLimit {
		m.TriggerStateDescription = fmt.Sprintf("register value %d is above the configured limit of %d", *m.RegisterReading, *mc.MeterHighLimit)
		return true
	}
	return false
}
