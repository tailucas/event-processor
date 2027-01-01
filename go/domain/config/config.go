package config

import "fmt"

// InputConfig mirrors Java InputConfig.
type InputConfig struct {
	ID                   int64  `json:"id"`
	DeviceKey            string `json:"device_key"`
	DeviceType           string `json:"device_type"`
	DeviceLabel          string `json:"device_label"`
	Customized           bool   `json:"customized"`
	AutoSchedule         bool   `json:"auto_schedule"`
	AutoScheduleEnable   string `json:"auto_schedule_enable"`
	AutoScheduleDisable  string `json:"auto_schedule_disable"`
	DeviceEnabled        *bool  `json:"device_enabled"`
	TriggerLatchDuration *int   `json:"trigger_latch_duration"`
	MultiTriggerRate     *int   `json:"multi_trigger_rate"`
	MultiTriggerInterval *int   `json:"multi_trigger_interval"`
	ActivationEscalation *int   `json:"activation_escalation"`
	GroupName            string `json:"group_name"`
	InfoNotify           bool   `json:"info_notify"`
}

// OutputConfig mirrors Java OutputConfig.
type OutputConfig struct {
	ID                  int64  `json:"id"`
	DeviceKey           string `json:"device_key"`
	DeviceType          string `json:"device_type"`
	DeviceLabel         string `json:"device_label"`
	DeviceParams        string `json:"device_params"`
	TriggerTopic        string `json:"trigger_topic"`
	TriggerInterval     *int   `json:"trigger_interval"`
	DeviceEnabled       *bool  `json:"device_enabled"`
	AutoSchedule        bool   `json:"auto_schedule"`
	AutoScheduleEnable  string `json:"auto_schedule_enable"`
	AutoScheduleDisable string `json:"auto_schedule_disable"`
}

// MeterConfig mirrors Java MeterConfig.
type MeterConfig struct {
	ID                        int64  `json:"id"`
	InputDeviceID             int64  `json:"input_device_id"`
	MeterValue                int    `json:"meter_value"`
	RegisterValue             int    `json:"register_value"`
	MeterReading              string `json:"meter_reading"`
	MeterIoTTopic             string `json:"meter_iot_topic"`
	MeterLowLimit             *int   `json:"meter_low_limit"`
	MeterHighLimit            *int   `json:"meter_high_limit"`
	MeterResetValue           *int   `json:"meter_reset_value"`
	MeterResetAdditive        bool   `json:"meter_reset_additive"`
	MeterReadingUnit          string `json:"meter_reading_unit"`
	MeterReadingUnitFactor    *int   `json:"meter_reading_unit_factor"`
	MeterReadingUnitPrecision *int   `json:"meter_reading_unit_precision"`
}

// HAConfig is minimal placeholder for Home Assistant discovery.
type HAConfig struct {
	Device *HAConfigDevice `json:"device"`
}

type HAConfigDevice struct {
	IDs  []string `json:"ids"`
	Name string   `json:"name"`
	Mf   string   `json:"mf"`
	Mdl  string   `json:"mdl"`
}

// UpdateMeterConfig normalizes and returns normalized register value.
func UpdateMeterConfig(mc *MeterConfig, registerValue int, meterValue *int) float64 {
	if registerValue < 0 {
		registerValue = 0
	}
	factor := 1
	if mc.MeterReadingUnitFactor != nil {
		factor = *mc.MeterReadingUnitFactor
	} else {
		mc.MeterReadingUnitFactor = &factor
	}
	precision := 0
	if mc.MeterReadingUnitPrecision != nil {
		precision = *mc.MeterReadingUnitPrecision
	} else {
		mc.MeterReadingUnitPrecision = &precision
	}
	if meterValue != nil {
		mc.MeterValue = *meterValue
	}
	mc.RegisterValue = registerValue
	normalized := float64(registerValue) / float64(factor)
	// format not fully; keep reading string simple
	mc.MeterReading = formatFloat(normalized, precision) + " " + mc.MeterReadingUnit
	return normalized
}

func formatFloat(v float64, prec int) string {
	return fmt.Sprintf("%.*f", prec, v)
}

func (i *InputConfig) IsDeviceEnabled() bool {
	if i.DeviceEnabled == nil {
		return false
	}
	return *i.DeviceEnabled
}
func (o *OutputConfig) IsDeviceEnabled() bool {
	if o.DeviceEnabled == nil {
		return false
	}
	return *o.DeviceEnabled
}

func (h *HAConfig) DeviceIDs() []string {
	if h.Device.IDs == nil {
		return nil
	}
	return h.Device.IDs
}
