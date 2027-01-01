package config

import (
	"encoding/json"
	"testing"
)

func TestConfigParity(t *testing.T) {
	// class mappings
	if GetConfigClass(ConfigTypeInputConfig) == nil {
		t.Fatal("input")
	}
	if GetConfigClass(ConfigTypeOutputConfig) == nil {
		t.Fatal("output")
	}
	if GetConfigClass(ConfigTypeMeterConfig) == nil {
		t.Fatal("meter")
	}
	if GetConfigClass(ConfigTypeHAConfig) == nil {
		t.Fatal("ha")
	}
	if GetConfigClass(ConfigTypeOutputLink) == nil {
		t.Fatal("link")
	}

	// input config
	jsonStr := `{"device_key":"Kitchen Smoke","device_type":"detector","device_label":"Kitchen Smoke","customized":true,"device_enabled":true,"trigger_latch_duration":300,"multi_trigger_rate":3,"multi_trigger_interval":60,"activation_escalation":900,"group_name":"detectors","info_notify":true}`
	var ic InputConfig
	if err := json.Unmarshal([]byte(jsonStr), &ic); err != nil {
		t.Fatal(err)
	}
	if ic.GetDeviceKey() != "Kitchen Smoke" || ic.GetDeviceType() != "detector" || ic.GetDeviceLabel() != "Kitchen Smoke" || !ic.IsCustomized() || !ic.IsDeviceEnabled() {
		t.Fatalf("ic=%+v", ic)
	}
	if *ic.GetTriggerLatchDuration() != 300 || *ic.GetMultiTriggerRate() != 3 || *ic.GetMultiTriggerInterval() != 60 || *ic.GetActivationEscalation() != 900 {
		t.Fatalf("ic=%+v", ic)
	}
	if ic.GetGroupName() != "detectors" || !ic.IsInfoNotify() {
		t.Fatalf("ic=%+v", ic)
	}
	if !contains(ic.String(), "Kitchen Smoke") {
		t.Fatal("str")
	}

	// null safety
	ic2 := &InputConfig{}
	func() {
		defer func() { recover() }()
		ic2.GetDeviceKey()
		t.Fatal("expected panic")
	}()
	if ic2.IsCustomized() || ic2.IsDeviceEnabled() || ic2.IsInfoNotify() {
		t.Fatal("null safety")
	}
	if ic2.GetTriggerLatchDuration() != nil || ic2.GetMultiTriggerRate() != nil || ic2.GetMultiTriggerInterval() != nil || ic2.GetActivationEscalation() != nil {
		t.Fatal("null pointers")
	}

	// output config
	jsonStr2 := `{"device_key":"siren-1","device_type":"siren","device_label":"Siren","device_params":"duration=10","trigger_topic":"event.trigger.siren","trigger_interval":60,"device_enabled":true}`
	var oc OutputConfig
	if err := json.Unmarshal([]byte(jsonStr2), &oc); err != nil {
		t.Fatal(err)
	}
	if oc.GetDeviceKey() != "siren-1" || oc.GetDeviceType() != "siren" || oc.GetDeviceLabel() != "Siren" || oc.GetDeviceParams() != "duration=10" || oc.GetTriggerTopic() != "event.trigger.siren" || *oc.GetTriggerInterval() != 60 || !oc.IsDeviceEnabled() {
		t.Fatalf("oc=%+v", oc)
	}
	if !contains(oc.String(), "siren-1") {
		t.Fatal("str")
	}
	// label fallback
	oc2 := &OutputConfig{}
	if oc2.GetDeviceLabel() != "" {
		t.Fatalf("label=%s", oc2.GetDeviceLabel())
	}
	var oc3 OutputConfig
	json.Unmarshal([]byte(`{"device_key":"siren-1"}`), &oc3)
	if oc3.GetDeviceLabel() != "siren-1" || oc3.IsDeviceEnabled() {
		t.Fatalf("oc3=%+v", oc3)
	}

	// meter config
	jsonStr3 := `{"meter_value":12,"register_value":12345,"meter_reading":"00123.45","meter_iot_topic":"meter/utility/reading","meter_low_limit":10,"meter_high_limit":65000,"meter_reset_value":0,"meter_reset_additive":true,"meter_reading_unit":"kL","meter_reading_unit_factor":1000,"meter_reading_unit_precision":2}`
	var mc MeterConfig
	if err := json.Unmarshal([]byte(jsonStr3), &mc); err != nil {
		t.Fatal(err)
	}
	if mc.GetMeterValue() != 12 || mc.GetRegisterValue() != 12345 || mc.GetMeterReading() != "00123.45" || mc.GetMeterIotTopic() != "meter/utility/reading" {
		t.Fatalf("mc=%+v", mc)
	}
	if *mc.GetMeterLowLimit() != 10 || *mc.GetMeterHighLimit() != 65000 || *mc.GetMeterResetValue() != 0 || !*mc.GetMeterResetAdditive() || mc.GetMeterReadingUnit() != "kL" || *mc.GetMeterReadingUnitFactor() != 1000 || *mc.GetMeterReadingUnitPrecision() != 2 {
		t.Fatalf("mc=%+v", mc)
	}
	if !contains(mc.String(), "00123.45") {
		t.Fatal("str")
	}

	// HA config
	jsonStr4 := `{"name":"Kitchen Motion","unique_id":"abc-123","state_topic":"ring/component/alarm/device-123/motion/state","device_class":"motion","command_topic":"ring/component/alarm/device-123/command","options":["a","b"],"unit_of_measurement":"C"}`
	var hc HAConfig
	if err := json.Unmarshal([]byte(jsonStr4), &hc); err != nil {
		t.Fatal(err)
	}
	if hc.GetName() != "Kitchen Motion" || hc.GetUniqueId() != "abc-123" || hc.GetStateTopic() != "ring/component/alarm/device-123/motion/state" || hc.GetDeviceClass() != "motion" || hc.GetCommandTopic() != "ring/component/alarm/device-123/command" {
		t.Fatalf("hc=%+v", hc)
	}
	opts := hc.GetOptions()
	if len(opts) != 2 || opts[0] != "a" || opts[1] != "b" {
		t.Fatalf("opts=%v", opts)
	}
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected panic")
			}
		}()
		opts.Add("c")
	}()
	if hc.GetUnitOfMeasurement() != "C" {
		t.Fatal("unit")
	}
	if hc.GetDevice() != nil {
		t.Fatal("device")
	}
	if !contains(hc.String(), "Kitchen Motion") {
		t.Fatal("str")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestHAConfigToleratesNumericAndBooleanScalars(t *testing.T) {
	jsonStr := `{"name":"Kitchen Motion","min":0,"max":100,"code_arm_required":true,"code_disarm_required":false,"options":["a",2],"device":{"ids":["device-1"],"name":"Front Door","mf":"Ring","mdl":"Alarm"}}`
	var hc HAConfig
	if err := json.Unmarshal([]byte(jsonStr), &hc); err != nil {
		t.Fatal(err)
	}
	if hc.GetName() != "Kitchen Motion" || hc.GetMin() != "0" || hc.GetMax() != "100" {
		t.Fatalf("hc=%+v", hc)
	}
	if hc.CodeArmRequired != "true" || hc.CodeDisarmRequired != "false" {
		t.Fatalf("arm=%q disarm=%q", hc.CodeArmRequired, hc.CodeDisarmRequired)
	}
	if len(hc.GetOptions()) != 2 || hc.GetOptions()[0] != "a" || hc.GetOptions()[1] != "2" {
		t.Fatalf("options=%v", hc.GetOptions())
	}
	if hc.GetDevice() == nil || len(hc.GetDevice().GetIds()) != 1 || hc.GetDevice().GetName() != "Front Door" {
		t.Fatalf("device=%+v", hc.GetDevice())
	}
}
