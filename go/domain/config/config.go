package config

import (
	"encoding/json"
	"fmt"
)

// InputConfig is the input device configuration.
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

// OutputConfig is the output device configuration.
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

// MeterConfig is the meter configuration.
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

// HAConfig is the Home Assistant discovery configuration.
type HAConfig struct {
	Name                string          `json:"name" msgpack:"name"`
	UniqueId            string          `json:"unique_id" msgpack:"unique_id"`
	StateTopic          string          `json:"state_topic" msgpack:"state_topic"`
	DeviceClass         string          `json:"device_class" msgpack:"device_class"`
	CodeArmRequired     string          `json:"code_arm_required" msgpack:"code_arm_required"`
	CodeDisarmRequired  string          `json:"code_disarm_required" msgpack:"code_disarm_required"`
	CommandTopic        string          `json:"command_topic" msgpack:"command_topic"`
	Icon                string          `json:"icon" msgpack:"icon"`
	JsonAttributesTopic string          `json:"json_attributes_topic" msgpack:"json_attributes_topic"`
	Options             StringList      `json:"options" msgpack:"options"`
	Min                 string          `json:"min" msgpack:"min"`
	Max                 string          `json:"max" msgpack:"max"`
	Mode                string          `json:"mode" msgpack:"mode"`
	EntityCategory      string          `json:"entity_category" msgpack:"entity_category"`
	AvailabilityTopic   string          `json:"availability_topic" msgpack:"availability_topic"`
	PayloadAvailable    string          `json:"payload_available" msgpack:"payload_available"`
	PayloadNotAvailable string          `json:"payload_not_available" msgpack:"payload_not_available"`
	StateClass          string          `json:"state_class" msgpack:"state_class"`
	SupportedFeatures   []string        `json:"supported_features" msgpack:"supported_features"`
	UnitOfMeasurement   string          `json:"unit_of_measurement" msgpack:"unit_of_measurement"`
	ValueTemplate       string          `json:"value_template" msgpack:"value_template"`
	Device              *HAConfigDevice `json:"device" msgpack:"device"`
	MqttTopic           string          `json:"-"`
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

type ConfigType string

const (
	ConfigTypeInputConfig  ConfigType = "INPUT_CONFIG"
	ConfigTypeOutputConfig ConfigType = "OUTPUT_CONFIG"
	ConfigTypeMeterConfig  ConfigType = "METER_CONFIG"
	ConfigTypeHAConfig     ConfigType = "HA_CONFIG"
	ConfigTypeOutputLink   ConfigType = "OUTPUT_LINK"
)

func GetConfigClass(ct ConfigType) interface{} {
	switch ct {
	case ConfigTypeInputConfig:
		return InputConfig{}
	case ConfigTypeOutputConfig:
		return OutputConfig{}
	case ConfigTypeMeterConfig:
		return MeterConfig{}
	case ConfigTypeHAConfig:
		return HAConfig{}
	case ConfigTypeOutputLink:
		return OutputConfig{}
	default:
		return nil
	}
}

type StringList []string

func (StringList) Add(string) { panic("UnsupportedOperationException") }

// InputConfig methods
func (i *InputConfig) GetDeviceKey() string {
	if i.DeviceKey == "" {
		panic("IllegalStateException: no device key")
	}
	return i.DeviceKey
}
func (i *InputConfig) GetDeviceType() string         { return i.DeviceType }
func (i *InputConfig) GetDeviceLabel() string        { return i.DeviceLabel }
func (i *InputConfig) IsCustomized() bool            { return i.Customized }
func (i *InputConfig) GetGroupName() string          { return i.GroupName }
func (i *InputConfig) IsInfoNotify() bool            { return i.InfoNotify }
func (i *InputConfig) GetTriggerLatchDuration() *int { return i.TriggerLatchDuration }
func (i *InputConfig) GetMultiTriggerRate() *int     { return i.MultiTriggerRate }
func (i *InputConfig) GetMultiTriggerInterval() *int { return i.MultiTriggerInterval }
func (i *InputConfig) GetActivationEscalation() *int { return i.ActivationEscalation }
func (i *InputConfig) String() string {
	return "InputConfig [deviceKey=" + i.DeviceKey + ", deviceType=" + i.DeviceType + ", deviceLabel=" + i.DeviceLabel + ", customized=" + boolStr(i.Customized) + ", deviceEnabled=" + boolPtrStr(i.DeviceEnabled) + ", triggerLatchDuration=" + intPtrStr(i.TriggerLatchDuration) + ", multiTriggerRate=" + intPtrStr(i.MultiTriggerRate) + ", multiTriggerInterval=" + intPtrStr(i.MultiTriggerInterval) + ", activationEscalation=" + intPtrStr(i.ActivationEscalation) + ", groupName=" + i.GroupName + ", infoNotify=" + boolStr(i.InfoNotify) + "]"
}

// OutputConfig methods
func (o *OutputConfig) GetDeviceKey() string  { return o.DeviceKey }
func (o *OutputConfig) GetDeviceType() string { return o.DeviceType }
func (o *OutputConfig) GetDeviceLabel() string {
	if o.DeviceLabel != "" {
		return o.DeviceLabel
	}
	return o.DeviceKey
}
func (o *OutputConfig) GetDeviceParams() string  { return o.DeviceParams }
func (o *OutputConfig) GetTriggerTopic() string  { return o.TriggerTopic }
func (o *OutputConfig) GetTriggerInterval() *int { return o.TriggerInterval }
func (o *OutputConfig) String() string {
	return "OutputConfig [deviceKey=" + o.DeviceKey + ", deviceType=" + o.DeviceType + ", deviceLabel=" + o.DeviceLabel + ", deviceParams=" + o.DeviceParams + ", triggerTopic=" + o.TriggerTopic + ", trigger_interval=" + intPtrStr(o.TriggerInterval) + ", device_enabled=" + boolPtrStr(o.DeviceEnabled) + "]"
}

// MeterConfig methods
func (m *MeterConfig) GetMeterValue() int                 { return m.MeterValue }
func (m *MeterConfig) GetRegisterValue() int              { return m.RegisterValue }
func (m *MeterConfig) GetMeterReading() string            { return m.MeterReading }
func (m *MeterConfig) GetMeterIotTopic() string           { return m.MeterIoTTopic }
func (m *MeterConfig) GetMeterLowLimit() *int             { return m.MeterLowLimit }
func (m *MeterConfig) GetMeterHighLimit() *int            { return m.MeterHighLimit }
func (m *MeterConfig) GetMeterResetValue() *int           { return m.MeterResetValue }
func (m *MeterConfig) GetMeterResetAdditive() *bool       { return &m.MeterResetAdditive }
func (m *MeterConfig) GetMeterReadingUnit() string        { return m.MeterReadingUnit }
func (m *MeterConfig) GetMeterReadingUnitFactor() *int    { return m.MeterReadingUnitFactor }
func (m *MeterConfig) GetMeterReadingUnitPrecision() *int { return m.MeterReadingUnitPrecision }
func (m *MeterConfig) String() string {
	return "MeterConfig [meter_value=" + fmt.Sprint(m.MeterValue) + ", register_value=" + fmt.Sprint(m.RegisterValue) + ", meter_reading=" + m.MeterReading + ", meter_iot_topic=" + m.MeterIoTTopic + ", meter_low_limit=" + intPtrStr(m.MeterLowLimit) + ", meter_high_limit=" + intPtrStr(m.MeterHighLimit) + ", meter_reset_value=" + intPtrStr(m.MeterResetValue) + ", meter_reset_additive=" + boolStr(m.MeterResetAdditive) + ", meter_reading_unit=" + m.MeterReadingUnit + ", meter_reading_unit_factor=" + intPtrStr(m.MeterReadingUnitFactor) + ", meter_reading_unit_precision=" + intPtrStr(m.MeterReadingUnitPrecision) + "]"
}

// HAConfig methods
func (h *HAConfig) GetName() string                { return h.Name }
func (h *HAConfig) GetUniqueId() string            { return h.UniqueId }
func (h *HAConfig) GetStateTopic() string          { return h.StateTopic }
func (h *HAConfig) GetDeviceClass() string         { return h.DeviceClass }
func (h *HAConfig) GetCommandTopic() string        { return h.CommandTopic }
func (h *HAConfig) GetIcon() string                { return h.Icon }
func (h *HAConfig) GetJsonAttributesTopic() string { return h.JsonAttributesTopic }
func (h *HAConfig) GetOptions() StringList {
	if h.Options == nil {
		return nil
	}
	cp := make(StringList, len(h.Options))
	copy(cp, h.Options)
	return cp
}
func (h *HAConfig) GetMin() string                 { return h.Min }
func (h *HAConfig) GetMax() string                 { return h.Max }
func (h *HAConfig) GetMode() string                { return h.Mode }
func (h *HAConfig) GetEntityCategory() string      { return h.EntityCategory }
func (h *HAConfig) GetAvailabilityTopic() string   { return h.AvailabilityTopic }
func (h *HAConfig) GetPayloadAvailable() string    { return h.PayloadAvailable }
func (h *HAConfig) GetPayloadNotAvailable() string { return h.PayloadNotAvailable }
func (h *HAConfig) GetStateClass() string          { return h.StateClass }
func (h *HAConfig) GetSupportedFeatures() []string {
	if h.SupportedFeatures == nil {
		return nil
	}
	cp := make([]string, len(h.SupportedFeatures))
	copy(cp, h.SupportedFeatures)
	return cp
}
func (h *HAConfig) GetUnitOfMeasurement() string { return h.UnitOfMeasurement }
func (h *HAConfig) GetValueTemplate() string     { return h.ValueTemplate }
func (h *HAConfig) GetDevice() *HAConfigDevice   { return h.Device }
func (h *HAConfig) GetMqttTopic() string         { return h.MqttTopic }
func (h *HAConfig) String() string               { return "HAConfig [name=" + h.Name + "]" }
func (h *HAConfig) SetMqttTopic(topic string)    { h.MqttTopic = topic }

// HAConfig fields need to be defined. Update struct above via separate? We'll add fields here? They must be in struct. We'll modify struct separately.

func boolStr(v bool) string {
	if v {
		return "true"
	}
	return "false"
}
func boolPtrStr(v *bool) string {
	if v == nil {
		return "<nil>"
	}
	if *v {
		return "true"
	}
	return "false"
}
func intPtrStr(v *int) string {
	if v == nil {
		return "<nil>"
	}
	return fmt.Sprint(*v)
}

func (d *HAConfigDevice) GetIds() []string {
	if d == nil {
		return nil
	}
	return d.IDs
}
func (d *HAConfigDevice) GetName() string {
	if d == nil {
		return ""
	}
	return d.Name
}
func (d *HAConfigDevice) GetMf() string {
	if d == nil {
		return ""
	}
	return d.Mf
}
func (d *HAConfigDevice) GetMdl() string {
	if d == nil {
		return ""
	}
	return d.Mdl
}

// UnmarshalJSON tolerates Home Assistant discovery payloads: numeric and
// boolean values are accepted for String fields (for example min/max and
// code_arm_required).
func (h *HAConfig) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	decodeString(raw, "name", &h.Name)
	decodeString(raw, "unique_id", &h.UniqueId)
	decodeString(raw, "state_topic", &h.StateTopic)
	decodeString(raw, "device_class", &h.DeviceClass)
	decodeString(raw, "code_arm_required", &h.CodeArmRequired)
	decodeString(raw, "code_disarm_required", &h.CodeDisarmRequired)
	decodeString(raw, "command_topic", &h.CommandTopic)
	decodeString(raw, "icon", &h.Icon)
	decodeString(raw, "json_attributes_topic", &h.JsonAttributesTopic)
	decodeString(raw, "min", &h.Min)
	decodeString(raw, "max", &h.Max)
	decodeString(raw, "mode", &h.Mode)
	decodeString(raw, "entity_category", &h.EntityCategory)
	decodeString(raw, "availability_topic", &h.AvailabilityTopic)
	decodeString(raw, "payload_available", &h.PayloadAvailable)
	decodeString(raw, "payload_not_available", &h.PayloadNotAvailable)
	decodeString(raw, "state_class", &h.StateClass)
	decodeString(raw, "unit_of_measurement", &h.UnitOfMeasurement)
	decodeString(raw, "value_template", &h.ValueTemplate)
	h.Options = decodeStringList(raw["options"])
	h.SupportedFeatures = decodeStringList(raw["supported_features"])
	if v, ok := raw["device"]; ok && string(v) != "null" {
		var device HAConfigDevice
		if err := json.Unmarshal(v, &device); err == nil {
			h.Device = &device
		}
	}
	return nil
}

func decodeString(raw map[string]json.RawMessage, key string, target *string) {
	v, ok := raw[key]
	if !ok || string(v) == "null" {
		return
	}
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		*target = s
		return
	}
	var any interface{}
	if err := json.Unmarshal(v, &any); err == nil {
		*target = fmt.Sprint(any)
	}
}

func decodeStringList(v json.RawMessage) []string {
	if len(v) == 0 || string(v) == "null" {
		return nil
	}
	var list []interface{}
	if err := json.Unmarshal(v, &list); err != nil {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		out = append(out, fmt.Sprint(item))
	}
	return out
}

// HAConfigDevice accepts ids given as numbers as well as strings.
func (d *HAConfigDevice) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	decodeString(raw, "name", &d.Name)
	decodeString(raw, "mf", &d.Mf)
	decodeString(raw, "mdl", &d.Mdl)
	d.IDs = decodeStringList(raw["ids"])
	return nil
}
