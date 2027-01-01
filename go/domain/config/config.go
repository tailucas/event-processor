package config

import "fmt"

// InputConfig mirrors Java InputConfig.
type InputConfig struct {
	ID                   int64  `json:"id" msgpack:"id"`
	DeviceKey            string `json:"device_key" msgpack:"device_key"`
	DeviceType           string `json:"device_type" msgpack:"device_type"`
	DeviceLabel          string `json:"device_label" msgpack:"device_label"`
	Customized           bool   `json:"customized" msgpack:"customized"`
	AutoSchedule         bool   `json:"auto_schedule" msgpack:"auto_schedule"`
	AutoScheduleEnable   string `json:"auto_schedule_enable" msgpack:"auto_schedule_enable"`
	AutoScheduleDisable  string `json:"auto_schedule_disable" msgpack:"auto_schedule_disable"`
	DeviceEnabled        *bool  `json:"device_enabled" msgpack:"device_enabled"`
	TriggerLatchDuration *int   `json:"trigger_latch_duration" msgpack:"trigger_latch_duration"`
	MultiTriggerRate     *int   `json:"multi_trigger_rate" msgpack:"multi_trigger_rate"`
	MultiTriggerInterval *int   `json:"multi_trigger_interval" msgpack:"multi_trigger_interval"`
	ActivationEscalation *int   `json:"activation_escalation" msgpack:"activation_escalation"`
	GroupName            string `json:"group_name" msgpack:"group_name"`
	InfoNotify           bool   `json:"info_notify" msgpack:"info_notify"`
}

// OutputConfig mirrors Java OutputConfig.
type OutputConfig struct {
	ID                  int64  `json:"id" msgpack:"id"`
	DeviceKey           string `json:"device_key" msgpack:"device_key"`
	DeviceType          string `json:"device_type" msgpack:"device_type"`
	DeviceLabel         string `json:"device_label" msgpack:"device_label"`
	DeviceParams        string `json:"device_params" msgpack:"device_params"`
	TriggerTopic        string `json:"trigger_topic" msgpack:"trigger_topic"`
	TriggerInterval     *int   `json:"trigger_interval" msgpack:"trigger_interval"`
	DeviceEnabled       *bool  `json:"device_enabled" msgpack:"device_enabled"`
	AutoSchedule        bool   `json:"auto_schedule" msgpack:"auto_schedule"`
	AutoScheduleEnable  string `json:"auto_schedule_enable" msgpack:"auto_schedule_enable"`
	AutoScheduleDisable string `json:"auto_schedule_disable" msgpack:"auto_schedule_disable"`
}

// MeterConfig mirrors Java MeterConfig.
type MeterConfig struct {
	ID                        int64  `json:"id" msgpack:"id"`
	InputDeviceID             int64  `json:"input_device_id" msgpack:"input_device_id"`
	MeterValue                int    `json:"meter_value" msgpack:"meter_value"`
	RegisterValue             int    `json:"register_value" msgpack:"register_value"`
	MeterReading              string `json:"meter_reading" msgpack:"meter_reading"`
	MeterIoTTopic             string `json:"meter_iot_topic" msgpack:"meter_iot_topic"`
	MeterLowLimit             *int   `json:"meter_low_limit" msgpack:"meter_low_limit"`
	MeterHighLimit            *int   `json:"meter_high_limit" msgpack:"meter_high_limit"`
	MeterResetValue           *int   `json:"meter_reset_value" msgpack:"meter_reset_value"`
	MeterResetAdditive        bool   `json:"meter_reset_additive" msgpack:"meter_reset_additive"`
	MeterReadingUnit          string `json:"meter_reading_unit" msgpack:"meter_reading_unit"`
	MeterReadingUnitFactor    *int   `json:"meter_reading_unit_factor" msgpack:"meter_reading_unit_factor"`
	MeterReadingUnitPrecision *int   `json:"meter_reading_unit_precision" msgpack:"meter_reading_unit_precision"`
}

// HAConfig is minimal placeholder for Home Assistant discovery.
type HAConfig struct {
	Device *HAConfigDevice `json:"device" msgpack:"device"`
}

type HAConfigDevice struct {
	IDs  []string `json:"ids" msgpack:"ids"`
	Name string   `json:"name" msgpack:"name"`
	Mf   string   `json:"mf" msgpack:"mf"`
	Mdl  string   `json:"mdl" msgpack:"mdl"`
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
