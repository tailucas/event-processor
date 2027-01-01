package device

import (
	"testing"

	config "github.com/tailucas/event-processor/domain/config"
)

type mockHaProvider struct {
	cfg *config.HAConfig
}

func (m *mockHaProvider) GetHaConfig(deviceID string) *config.HAConfig { return m.cfg }
func (m *mockHaProvider) FetchMeterConfig(deviceKey string) (*config.MeterConfig, error) {
	return nil, nil
}

func haConfigWithIds(name string, ids []string) *config.HAConfig {
	return &config.HAConfig{Device: &config.HAConfigDevice{IDs: ids, Name: name, Mf: "Ring", Mdl: "Alarm"}}
}

func TestRingJavaParity(t *testing.T) {
	const statusTopic = "ring/component/alarm/device-123/status"
	const motionTopic = "ring/component/alarm/device-123/motion/state"

	r := &Ring{}
	if err := r.SetMqttTopic(statusTopic); err != nil {
		t.Fatal(err)
	}
	if r.GetMqttTopic() != statusTopic || r.ComponentId != "component" || r.ComponentName != "alarm" || r.DeviceId != "device-123" || r.UpdateType != "status" || r.UpdateSubject != "" {
		t.Fatalf("parsed=%+v", r)
	}
	if r.GetState() != "" {
		t.Fatalf("state=%s", r.GetState())
	}

	r2 := &Ring{}
	if err := r2.SetMqttTopic(motionTopic, "ON"); err != nil {
		t.Fatal(err)
	}
	if r2.UpdateSubject != "motion" || r2.UpdateType != "state" || r2.GetState() != "ON" || r2.GetDeviceKey() != "device-123" {
		t.Fatalf("parsed=%+v", r2)
	}

	// invalid topics
	for _, topic := range []string{"ring/only/three", "other/component/alarm/device-123/status", "ring/component/alarm/device-123/notstatus", "ring/component/alarm/device-123/motion/state/extra"} {
		rr := &Ring{}
		if err := rr.SetMqttTopic(topic); err == nil {
			t.Fatalf("expected error for %s", topic)
		}
	}

	// topic description
	r3 := &Ring{}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected panic")
			}
		}()
		r3.GetTopicDescription()
	}()
	r3.SetMqttTopic(statusTopic)
	if got := r3.GetTopicDescription(); got != "Ring device device-123 (status)" {
		t.Fatalf("got %s", got)
	}
	r3.SetMqttTopic(motionTopic, "ON")
	if got := r3.GetTopicDescription(); got != "Ring device device-123 (state motion)" {
		t.Fatalf("got %s", got)
	}

	// device characteristics
	r4 := &Ring{}
	r4.SetMqttTopic(statusTopic)
	if r4.GetDeviceType() != "ring" || r4.GetGroupName() != "Ring" || r4.GetLocation() != "" || !r4.IsInput() || r4.IsOutput() || r4.GetEventDetail() != "" {
		t.Fatalf("chars=%+v", r4)
	}
	r4.SetMqttTopic(motionTopic, "ON")
	if r4.GetDeviceType() != "motion" {
		t.Fatalf("type=%s", r4.GetDeviceType())
	}

	// heartbeat
	r5 := &Ring{}
	r5.SetMqttTopic(statusTopic, "online")
	if !r5.IsHeartbeat() {
		t.Fatal("status online heartbeat")
	}
	r6 := &Ring{}
	r6.SetMqttTopic("ring/component/alarm/device-123/motion/attributes", "{}")
	if !r6.IsHeartbeat() {
		t.Fatal("attributes heartbeat")
	}
	r7 := &Ring{}
	r7.SetMqttTopic("ring/component/alarm/device-123/info/state", "junk")
	if !r7.IsHeartbeat() {
		t.Fatal("info heartbeat")
	}
	r8 := &Ring{}
	r8.SetMqttTopic(motionTopic, "ON")
	if r8.IsHeartbeat() {
		t.Fatal("motion not heartbeat")
	}
	r9 := &Ring{}
	r9.SetMqttTopic("ring/component/alarm/device-123/motion/brightness", "50")
	if r9.IsHeartbeat() {
		t.Fatal("unknown not heartbeat")
	}

	// triggers
	r10 := &Ring{}
	r10.SetMqttTopic("ring/component/alarm/device-123/motion/state", "ON")
	if !r10.WouldTriggerOutput(nil) || r10.GetTriggerStateDescription() != "Motion is ON" {
		t.Fatalf("trigger=%v desc=%s", r10.WouldTriggerOutput(nil), r10.GetTriggerStateDescription())
	}
	if !r10.IsOperationalEvent() {
		t.Fatal("motion operational")
	}
	r11 := &Ring{}
	r11.SetMqttTopic("ring/component/alarm/device-123/alarm/state", "DISARMED")
	if r11.WouldTriggerOutput(nil) {
		t.Fatal("disarmed")
	}
	r12 := &Ring{}
	r12.SetMqttTopic(motionTopic, "OFF")
	if r12.WouldTriggerOutput(nil) {
		t.Fatal("off")
	}
	r13 := &Ring{}
	r13.SetMqttTopic("ring/component/alarm/device-123/siren/state", "ARMED_AWAY")
	if r13.WouldTriggerOutput(nil) {
		t.Fatal("armed away")
	}
	r14 := &Ring{}
	r14.SetMqttTopic("ring/component/alarm/device-123/brightness/state", "ON")
	if r14.WouldTriggerOutput(nil) {
		t.Fatal("non-trigger subject")
	}
	r15 := &Ring{}
	r15.SetMqttTopic("ring/component/alarm/device-123/info/state", "ON")
	if r15.WouldTriggerOutput(nil) {
		t.Fatal("info not trigger")
	}
	r16 := &Ring{}
	r16.SetMqttTopic(motionTopic)
	if r16.WouldTriggerOutput(nil) {
		t.Fatal("no state")
	}
	r17 := &Ring{}
	r17.SetMqttTopic(statusTopic, "online")
	if r17.WouldTriggerOutput(nil) {
		t.Fatal("status no trigger")
	}
	r18 := &Ring{}
	r18.SetMqttTopic("ring/component/alarm/device-123/motion/attributes", "x")
	if r18.WouldTriggerOutput(nil) {
		t.Fatal("attributes no trigger")
	}

	// doorbell
	r19 := &Ring{}
	r19.SetMqttTopic("ring/component/camera/54e0191a1d8d/ding/state", "ON")
	if !r19.WouldTriggerOutput(nil) || r19.GetTriggerStateDescription() != "Ding is ON" || !r19.IsOperationalEvent() {
		t.Fatalf("doorbell=%v %s", r19.WouldTriggerOutput(nil), r19.GetTriggerStateDescription())
	}
	r20 := &Ring{}
	r20.SetMqttTopic("ring/component/camera/54e0191a1d8d/motion/state", "ON")
	if !r20.WouldTriggerOutput(nil) {
		t.Fatal("camera motion")
	}
	r21 := &Ring{}
	r21.SetMqttTopic("ring/component/chime/90486cbb3b2c/snooze/state", "OFF")
	if r21.WouldTriggerOutput(nil) {
		t.Fatal("chime snooze")
	}

	// binary payload
	r22 := &Ring{}
	r22.SetMqttTopic("ring/component/camera/54e0191a1d8d/snapshot/image", "xxxx")
	r22.SetBinaryPayload([]byte{0xFF, 0xD8, 0xFF, 0xFE})
	if r22.GetState() != "binary_payload" {
		t.Fatalf("state=%s", r22.GetState())
	}
	if !r22.WouldTriggerOutput(nil) || r22.GetTriggerStateDescription() != "Snapshot available" || !r22.CarriesEvent() || !r22.IsOperationalEvent() {
		t.Fatalf("snapshot trigger=%v desc=%s", r22.WouldTriggerOutput(nil), r22.GetTriggerStateDescription())
	}
	if r22.GetEventDetail() != "snapshot" {
		t.Fatalf("detail=%s", r22.GetEventDetail())
	}
	if len(r22.GetImage()) != 4 {
		t.Fatalf("image len=%d", len(r22.GetImage()))
	}
	// copy
	payload := []byte{1, 2, 3}
	r23 := &Ring{}
	r23.SetBinaryPayload(payload)
	payload[0] = 9
	if r23.GetImage()[0] != 1 {
		t.Fatal("input copy")
	}
	r23.GetImage()[0] = 7
	if r23.GetImage()[0] != 1 {
		t.Fatal("output copy")
	}
	r24 := &Ring{}
	r24.SetMqttTopic("ring/component/alarm/device-1/contact/state", "OFF")
	if r24.GetImage() != nil || r24.CarriesEvent() || r24.GetEventDetail() != "" {
		t.Fatal("non-image")
	}
	r25 := &Ring{}
	r25.SetMqttTopic("ring/component/camera/54e0191a1d8d/snapshot/image", string(make([]byte, 4096)))
	if len(r25.GetState()) > 64 || len(r25.String()) >= 1000 || contains(r25.String(), "xxxx") {
		t.Fatalf("state len=%d str len=%d", len(r25.GetState()), len(r25.String()))
	}

	// event tags
	r26 := &Ring{}
	r26.SetMqttTopic("ring/location-1/alarm/device-123/motion/state", "ON")
	tags := r26.GetEventTags()
	expectedTags := map[string]string{
		"ring_component_id":   "location-1",
		"ring_component_name": "alarm",
		"ring_device_id":      "device-123",
		"ring_update_type":    "state",
		"ring_update_subject": "motion",
		"ring_state":          "ON",
		"ring_message_type":   "unknown",
	}
	for k, v := range expectedTags {
		if tags[k] != v {
			t.Fatalf("tag %s=%s want %s", k, tags[k], v)
		}
	}
	r27 := &Ring{}
	r27.SetMqttTopic(statusTopic)
	tags2 := r27.GetEventTags()
	if len(tags2) != 7 || tags2["ring_update_type"] != "status" || tags2["ring_update_subject"] != "unknown" || tags2["ring_state"] != "unknown" {
		t.Fatalf("tags2=%v", tags2)
	}
	r28 := &Ring{}
	r28.SetMqttTopic(motionTopic, "ON")
	r28.MessageType = "power_save"
	if r28.GetEventTags()["ring_message_type"] != "power_save" {
		t.Fatalf("msg type=%s", r28.GetEventTags()["ring_message_type"])
	}

	// operational events
	r29 := &Ring{}
	r29.SetMqttTopic(statusTopic, "online")
	if r29.IsOperationalEvent() {
		t.Fatal("online operational")
	}
	r30 := &Ring{}
	r30.SetMqttTopic(statusTopic, "offline")
	if !r30.IsOperationalEvent() {
		t.Fatal("offline operational")
	}
	r31 := &Ring{}
	r31.SetMqttTopic("ring/component/alarm/device-123/contact/state", "OFF")
	if !r31.IsOperationalEvent() {
		t.Fatal("contact operational")
	}
	r32 := &Ring{}
	r32.SetMqttTopic("ring/component/alarm/device-123/volume/state", "67")
	if r32.IsOperationalEvent() {
		t.Fatal("volume operational")
	}
	r33 := &Ring{}
	r33.SetMqttTopic("ring/component/alarm/device-123/info/state", "{}")
	if r33.IsOperationalEvent() {
		t.Fatal("info operational")
	}
	r34 := &Ring{}
	r34.SetMqttTopic("ring/component/alarm/device-123/motion/attributes", "{}")
	if r34.IsOperationalEvent() {
		t.Fatal("attributes operational")
	}

	// binary payload summarised
	r35 := &Ring{}
	r35.SetMqttTopic("ring/component/camera/54e0191a1d8d/snapshot/image", string(make([]byte, 4096)))
	if r35.GetState() != "binary_payload" {
		t.Fatalf("state=%s", r35.GetState())
	}

	// config lookup
	provider := &mockHaProvider{cfg: haConfigWithIds("Front Door", []string{"device-123"})}
	RingDeviceConfig = provider
	r36 := &Ring{}
	r36.SetMqttTopic(statusTopic)
	hc := r36.GetConfig()
	if hc == nil || r36.GetDeviceLabel() != "Front Door" {
		t.Fatalf("config=%v label=%s", hc, r36.GetDeviceLabel())
	}
	if desc := r36.GetDeviceDescription(); desc != "Ring Alarm (Front Door)" {
		t.Fatalf("desc=%s", desc)
	}
	// cached
	r36.GetConfig()
	if provider.cfg == nil {
		t.Fatal("provider")
	}
	// mismatched
	provider2 := &mockHaProvider{cfg: haConfigWithIds("Other", []string{"device-999"})}
	RingDeviceConfig = provider2
	r37 := &Ring{}
	r37.SetMqttTopic(statusTopic)
	if r37.GetConfig() != nil || r37.GetDeviceLabel() != "" || r37.GetDeviceDescription() != "" {
		t.Fatalf("mismatched config=%v", r37.GetConfig())
	}
	// missing
	RingDeviceConfig = &mockHaProvider{cfg: nil}
	r38 := &Ring{}
	r38.SetMqttTopic(statusTopic)
	if r38.GetConfig() != nil {
		t.Fatal("missing config")
	}

	// chime info
	r39 := &Ring{}
	r39.SetMqttTopic("ring/component/chime/90486cbb3b2c/info/state")
	r39.WirelessNetwork = "No"
	v := -52
	r39.WirelessSignal = &v
	if !r39.IsHeartbeat() || r39.GetBatteryLevel() != nil || r39.GetDeviceKey() != "90486cbb3b2c" || r39.GetDeviceType() != "info" {
		t.Fatalf("chime=%+v", r39)
	}

	// camera component topics
	r40 := &Ring{}
	r40.SetMqttTopic("ring/cfee52e0-fb85-46a7-868e-22436bef6123/camera/54e0191a1d8d/wireless/attributes")
	if r40.ComponentName != "camera" || r40.GetDeviceKey() != "54e0191a1d8d" || r40.GetDeviceType() != "wireless" || r40.UpdateType != "attributes" {
		t.Fatalf("camera topic=%+v", r40)
	}
}
