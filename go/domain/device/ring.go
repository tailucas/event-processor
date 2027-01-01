package device

import (
	"encoding/json"
	"fmt"
	"github.com/vmihailenco/msgpack/v5"
	"log/slog"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/tailucas/event-processor/adapter/metrics"
	config "github.com/tailucas/event-processor/domain/config"
)

type DeviceConfigProvider interface {
	GetHaConfig(deviceID string) *config.HAConfig
	FetchMeterConfig(deviceKey string) (*config.MeterConfig, error)
}

var RingDeviceConfig DeviceConfigProvider
var RingDeviceState *DeviceState

type Ring struct {
	// inconsistent casing preserved from Java
	ArmedBy      string `json:"ArmedBy" msgpack:"ArmedBy"`
	ArmedTime    string `json:"ArmedTime" msgpack:"ArmedTime"`
	DisarmedBy   string `json:"DisarmedBy" msgpack:"DisarmedBy"`
	DisarmedTime string `json:"DisarmedTime" msgpack:"DisarmedTime"`

	AcStatus         string  `json:"acStatus" msgpack:"acStatus"`
	AlarmState       string  `json:"alarmState" msgpack:"alarmState"`
	AlarmClearedBy   string  `json:"alarmClearedBy" msgpack:"alarmClearedBy"`
	AlarmClearedTime string  `json:"alarmClearedTime" msgpack:"alarmClearedTime"`
	AuxBatteryLevel  string  `json:"auxBatteryLevel" msgpack:"auxBatteryLevel"`
	AuxBatteryStatus string  `json:"auxBatteryStatus" msgpack:"auxBatteryStatus"`
	BatteryLevel     *int    `json:"batteryLevel" msgpack:"batteryLevel"`
	BatteryStatus    string  `json:"batteryStatus" msgpack:"batteryStatus"`
	BatteryLife      *int    `json:"batteryLife" msgpack:"batteryLife"`
	BatteryLife2     *int    `json:"batteryLife2" msgpack:"batteryLife2"`
	Brightness       float64 `json:"brightness" msgpack:"brightness"`
	Chirps           string  `json:"chirps" msgpack:"chirps"`
	CommStatus       string  `json:"commStatus" msgpack:"commStatus"`
	EntrySecondsLeft string  `json:"entrySecondsLeft" msgpack:"entrySecondsLeft"`
	ExitSecondsLeft  string  `json:"exitSecondsLeft" msgpack:"exitSecondsLeft"`
	FirmwareStatus   string  `json:"firmwareStatus" msgpack:"firmwareStatus"`
	LastArmedBy      string  `json:"lastArmedBy" msgpack:"lastArmedBy"`
	LastArmedTime    string  `json:"lastArmedTime" msgpack:"lastArmedTime"`
	LastDisarmedBy   string  `json:"lastDisarmedBy" msgpack:"lastDisarmedBy"`
	LastDisarmedTime string  `json:"lastDisarmedTime" msgpack:"lastDisarmedTime"`
	LastCommTime     string  `json:"lastCommTime" msgpack:"lastCommTime"`
	LastUpdate       string  `json:"lastUpdate" msgpack:"lastUpdate"`
	LinkQuality      string  `json:"linkQuality" msgpack:"linkQuality"`
	MaxVolume        float64 `json:"maxVolume" msgpack:"maxVolume"`
	PowerSave        string  `json:"powerSave" msgpack:"powerSave"`
	SerialNumber     string  `json:"serialNumber" msgpack:"serialNumber"`
	TamperStatus     string  `json:"tamperStatus" msgpack:"tamperStatus"`
	TargetState      string  `json:"targetState" msgpack:"targetState"`
	Volume           float64 `json:"volume" msgpack:"volume"`
	WirelessSignal   *int    `json:"wirelessSignal" msgpack:"wirelessSignal"`
	WirelessNetwork  string  `json:"wirelessNetwork" msgpack:"wirelessNetwork"`
	Image            []byte  `json:"image" msgpack:"image"`
	MessageType      string  `json:"message_type" msgpack:"message_type"`

	// derived from topic
	ComponentId             string           `json:"-" msgpack:"-"`
	ComponentName           string           `json:"-" msgpack:"-"`
	DeviceId                string           `json:"-" msgpack:"-"`
	MqttTopic               string           `json:"-" msgpack:"-"`
	State                   string           `json:"-" msgpack:"-"`
	UpdateType              string           `json:"-" msgpack:"-"`
	UpdateSubject           string           `json:"-" msgpack:"-"`
	HAConfig                *config.HAConfig `json:"-" msgpack:"-"`
	TriggerStateDescription string           `json:"-" msgpack:"-"`
}

const (
	RingBatteryLevelMetric   = "ring_battery_level"
	RingWirelessSignalMetric = "ring_wireless_signal"
	RingBatteryLifeMetric    = "ring_battery_life"
)

var ringTriggers = map[string]bool{
	"alarm":   true,
	"contact": true,
	"ding":    true,
	"motion":  true,
	"fire":    true,
	"police":  true,
	"siren":   true,
}

var ringNonTriggerStates = map[string]bool{
	"OFF":        true,
	"ARMING":     true,
	"DISARMED":   true,
	"ARMED_HOME": true,
	"ARMED_AWAY": true,
	"PENDING":    true,
}

func (r *Ring) SetMqttTopic(topic string, payload ...string) error {
	p := ""
	if len(payload) > 0 {
		p = payload[0]
	}
	return r.SetMqttTopicWithPayload(topic, p)
}

func (r *Ring) SetMqttTopicWithPayload(topic string, payload string) error {
	parts := strings.Split(topic, "/")
	if len(parts) < 5 {
		return fmt.Errorf("%s is an invalid MQTT topic", topic)
	}
	if parts[0] != "ring" {
		return fmt.Errorf("%s must start with ring/", topic)
	}
	r.ComponentId = parts[1]
	r.ComponentName = parts[2]
	r.DeviceId = parts[3]
	r.MqttTopic = topic
	if len(parts) == 5 {
		if parts[4] != "status" {
			return fmt.Errorf("%s unexpected topic key %s", topic, parts[4])
		}
		r.UpdateSubject = ""
		r.UpdateType = parts[4]
	} else if len(parts) == 6 {
		r.UpdateSubject = parts[4]
		r.UpdateType = parts[5]
	} else {
		return fmt.Errorf("%s topic has unexpected elements", topic)
	}
	r.State = summarizePayload(payload)
	return nil
}

func (r *Ring) SetBinaryPayload(payload []byte) {
	if payload == nil {
		r.Image = nil
		return
	}
	cp := append([]byte(nil), payload...)
	r.Image = cp
	r.State = "binary_payload"
}

func summarizePayload(payload string) string {
	if payload == "" {
		return ""
	}
	if len(payload) <= 64 {
		return payload
	}
	return "binary_payload"
}

func (r *Ring) getHAConfigCached() *config.HAConfig {
	if r.HAConfig != nil && r.HAConfig.Device != nil {
		return r.HAConfig
	}
	if RingDeviceConfig == nil || r.DeviceId == "" {
		return nil
	}
	hc := RingDeviceConfig.GetHaConfig(r.DeviceId)
	if hc == nil || hc.Device == nil {
		return nil
	}
	matched := false
	for _, id := range hc.Device.IDs {
		if id == r.DeviceId {
			matched = true
			break
		}
	}
	if !matched {
		return nil
	}
	r.HAConfig = hc
	return hc
}

func (r *Ring) GetConfig() interface{} {
	if hc := r.getHAConfigCached(); hc != nil {
		return hc
	}
	return nil
}

func (r *Ring) getTopicDescriptionSafe() string {
	if r.DeviceId == "" || r.UpdateType == "" {
		return ""
	}
	if r.UpdateSubject != "" {
		return fmt.Sprintf("Ring device %s (%s %s)", r.DeviceId, r.UpdateType, r.UpdateSubject)
	}
	return fmt.Sprintf("Ring device %s (%s)", r.DeviceId, r.UpdateType)
}

func (r *Ring) GetTopicDescription() string {
	if r.DeviceId == "" || r.UpdateType == "" {
		panic("IllegalStateException: No device information is set.")
	}
	if r.UpdateSubject != "" {
		return fmt.Sprintf("Ring device %s (%s %s)", r.DeviceId, r.UpdateType, r.UpdateSubject)
	}
	return fmt.Sprintf("Ring device %s (%s)", r.DeviceId, r.UpdateType)
}

func (r *Ring) GetEventDetail() string {
	if r.UpdateType == "image" {
		return r.UpdateSubject
	}
	return ""
}

func (r *Ring) GetEventTags() map[string]string {
	tags := map[string]string{
		"ring_component_id":   tagValue(r.ComponentId),
		"ring_component_name": tagValue(r.ComponentName),
		"ring_device_id":      tagValue(r.DeviceId),
		"ring_update_type":    tagValue(r.UpdateType),
		"ring_update_subject": tagValue(r.UpdateSubject),
		"ring_state":          tagValue(r.State),
		"ring_message_type":   tagValue(r.MessageType),
	}
	return tags
}

func (r *Ring) GetDeviceDescription() string {
	hc, _ := r.GetConfig().(*config.HAConfig)
	if hc == nil || hc.Device == nil {
		return ""
	}
	return fmt.Sprintf("%s %s (%s)", hc.Device.Mf, hc.Device.Mdl, hc.Device.Name)
}

func (r *Ring) GetDiscoveredConfig() *config.HAConfig {
	if r.HAConfig != nil && r.HAConfig.Device != nil {
		return r.HAConfig
	}
	if RingDeviceConfig == nil || r.DeviceId == "" {
		return nil
	}
	hc := RingDeviceConfig.GetHaConfig(r.DeviceId)
	if hc == nil || hc.Device == nil {
		return nil
	}
	// match ids
	matched := false
	for _, id := range hc.Device.IDs {
		if id == r.DeviceId {
			matched = true
			break
		}
	}
	if !matched {
		return nil
	}
	r.HAConfig = hc
	return hc
}

func (r *Ring) GetDeviceKey() string { return r.DeviceId }
func (r *Ring) GetDeviceLabel() string {
	hc := r.GetDiscoveredConfig()
	if hc != nil && hc.Device != nil {
		return hc.Device.Name
	}
	return ""
}
func (r *Ring) GetDeviceType() string {
	if r.UpdateSubject == "" {
		return "ring"
	}
	return r.UpdateSubject
}
func (r *Ring) GetMessageType() string { return r.MessageType }
func (r *Ring) GetGroupName() string   { return "Ring" }
func (r *Ring) GetLocation() string    { return "" }
func (r *Ring) GetTriggerStateDescription() string {
	if r.TriggerStateDescription == "" {
		return "unspecified"
	}
	return r.TriggerStateDescription
}
func (r *Ring) GetType() Type  { return TypeBase }
func (r *Ring) IsActive() bool { return false }
func (r *Ring) IsInput() bool  { return true }
func (r *Ring) IsOutput() bool { return false }
func (r *Ring) IsHeartbeat() bool {
	switch r.UpdateType {
	case "attributes":
		return true
	case "status":
		return true
	case "state":
		if r.UpdateSubject == "" {
			return false
		}
		if r.UpdateSubject == "info" {
			return true
		}
		return false
	default:
		return false
	}
}
func (r *Ring) CarriesEvent() bool { return r.UpdateType == "image" }
func (r *Ring) WouldTriggerOutput(cfg *config.InputConfig) bool {
	switch r.UpdateType {
	case "image":
		r.TriggerStateDescription = capitalizeSubject(r.UpdateSubject) + " available"
		return true
	case "state":
		if r.UpdateSubject == "" {
			return false
		}
		if r.UpdateSubject == "info" {
			return false
		}
		if _, ok := ringTriggers[r.UpdateSubject]; !ok {
			return false
		}
		if r.State == "" {
			return false
		}
		if ringNonTriggerStates[strings.ToUpper(r.State)] {
			return false
		}
		r.TriggerStateDescription = capitalizeSubject(r.UpdateSubject) + " is " + r.State
		return true
	default:
		return false
	}
}

func (r *Ring) ReportEvent() {
	eventTags := map[string]string{
		"ring_component_id":   tagValue(r.ComponentId),
		"ring_component_name": tagValue(r.ComponentName),
		"ring_device_id":      tagValue(r.DeviceId),
		"ring_update_type":    tagValue(r.UpdateType),
		"ring_update_subject": tagValue(r.UpdateSubject),
		"ring_state":          tagValue(r.State),
		"ring_message_type":   tagValue(r.MessageType),
	}
	args := []interface{}{"ring_topic", tagValue(r.MqttTopic)}
	if r.Image != nil {
		args = append(args, "ring_payload_type", DetectPayloadType(r.Image), "ring_payload_bytes", len(r.Image))
	}
	for k, v := range eventTags {
		args = append(args, k, v)
	}
	if r.IsOperationalEvent() {
		slog.Info("Ring event", args...)
	} else {
		slog.Debug("Ring event", args...)
	}
	if m := metrics.GetInstance(); m != nil {
		m.PostMetric("ring_event", nil, eventTags)
	}
	r.postHealthMetrics()
	if RingDeviceState != nil {
		RingDeviceState.RecordRing(r)
	}
}

func (ds *DeviceState) RecordRing(r *Ring) {
	if r == nil || r.DeviceId == "" {
		return
	}
	hc := r.GetDiscoveredConfig()
	discoveredLabel := ""
	discoveredModel := ""
	if hc != nil && hc.Device != nil {
		discoveredLabel = hc.Device.Name
		discoveredModel = strings.TrimSpace(hc.Device.Mf + " " + hc.Device.Mdl)
	}
	snap := DeviceSnapshot{
		DeviceKey:  r.DeviceId,
		Component:  r.ComponentName,
		LocationID: r.ComponentId,
		Label:      discoveredLabel,
		// fallback applied below
		Model:            discoveredModel,
		Availability:     "",
		DeviceReportedAt: r.LastUpdate,
		LastSeen:         time.Now().UTC().Format(time.RFC3339),
		States:           map[string]string{},
	}
	if r.UpdateType == "status" {
		snap.Availability = r.State
	}
	if r.UpdateSubject != "" && r.State != "" && r.State != "binary_payload" {
		snap.States[r.UpdateSubject] = r.State
	}
	if r.BatteryLevel != nil {
		snap.BatteryLevel = r.BatteryLevel
	}
	if r.BatteryLife != nil {
		snap.BatteryLife = r.BatteryLife
	}
	if r.BatteryStatus != "" {
		snap.BatteryStatus = r.BatteryStatus
	}
	if r.WirelessSignal != nil {
		snap.WirelessSignal = r.WirelessSignal
	}
	if r.WirelessNetwork != "" {
		snap.WirelessNetwork = r.WirelessNetwork
	}
	if r.TamperStatus != "" {
		snap.TamperStatus = r.TamperStatus
	}
	if r.CommStatus != "" {
		snap.CommStatus = r.CommStatus
	}
	if r.LinkQuality != "" {
		snap.LinkQuality = r.LinkQuality
	}
	if r.FirmwareStatus != "" {
		snap.FirmwareStatus = r.FirmwareStatus
	}
	if snap.Label == "" {
		snap.Label = r.DeviceId
	}
	ds.MergeSnapshot(snap)
}

func (r *Ring) postHealthMetrics() {
	healthTags := map[string]string{
		"input_label":         tagValue(r.discoveredDeviceLabel()),
		"ring_device_id":      tagValue(r.DeviceId),
		"ring_component_name": tagValue(r.ComponentName),
	}
	if r.BatteryLevel != nil {
		v := float64(*r.BatteryLevel)
		if m := metrics.GetInstance(); m != nil {
			m.PostMetric(RingBatteryLevelMetric, &v, healthTags)
		}
	}
	r.postBatteryLife("1", r.BatteryLife, healthTags)
	r.postBatteryLife("2", r.BatteryLife2, healthTags)
	if r.WirelessSignal != nil {
		v := float64(*r.WirelessSignal)
		if m := metrics.GetInstance(); m != nil {
			m.PostMetric(RingWirelessSignalMetric, &v, healthTags)
		}
	}
}

func (r *Ring) postBatteryLife(slot string, value *int, healthTags map[string]string) {
	if value == nil || *value <= 0 {
		return
	}
	tags := map[string]string{}
	for k, v := range healthTags {
		tags[k] = v
	}
	tags["slot"] = slot
	v := float64(*value)
	if m := metrics.GetInstance(); m != nil {
		m.PostMetric(RingBatteryLifeMetric, &v, tags)
	}
}

func (r *Ring) discoveredDeviceLabel() string {
	hc := r.GetDiscoveredConfig()
	if hc == nil || hc.Device == nil {
		return ""
	}
	return hc.Device.Name
}

func tagValue(v string) string {
	if v == "" {
		return "unknown"
	}
	if len(v) > 64 {
		return v[:64]
	}
	return v
}

func (r *Ring) IsOperationalEvent() bool {
	if r.UpdateType == "status" {
		return !strings.EqualFold(r.State, "online")
	}
	if r.UpdateType == "image" {
		return true
	}
	if r.UpdateType == "state" && r.UpdateSubject != "" {
		if _, ok := ringTriggers[r.UpdateSubject]; ok {
			return true
		}
	}
	return false
}

func (r *Ring) GetMqttTopic() string { return r.MqttTopic }
func (r *Ring) GetState() string     { return r.State }

func (r *Ring) GetImage() []byte {
	if r.Image == nil {
		return nil
	}
	cp := make([]byte, len(r.Image))
	copy(cp, r.Image)
	return cp
}
func (r *Ring) String() string {
	return "Ring [acStatus=" + r.AcStatus + ", state=" + r.State + ", updateType=" + r.UpdateType + ", updateSubject=" + r.UpdateSubject + ", deviceId=" + r.DeviceId + ", mqttTopic=" + r.MqttTopic + ", haConfig=" + fmt.Sprint(r.HAConfig) + ", triggerStateDescription=" + r.TriggerStateDescription + "]"
}
func (r *Ring) GetBatteryLevel() *int { return r.BatteryLevel }
func (r *Ring) GetBatteryLife() *int  { return r.BatteryLife }

func capitalizeSubject(s string) string {
	parts := strings.Fields(strings.ReplaceAll(s, "_", " "))
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + strings.ToLower(p[1:])
		}
	}
	return strings.Join(parts, " ")
}

func (r *Ring) LastTriggered() time.Time {
	panic("UnsupportedOperationException: Unimplemented method 'lastTriggered'")
}
func (r *Ring) TriggerGroup() []*Device {
	panic("UnsupportedOperationException: Unimplemented method 'triggerGroup'")
}

func (r *Ring) MarshalMsgpack() ([]byte, error) {
	if r == nil {
		return msgpack.Marshal(nil)
	}
	wire := make(map[string]interface{})
	v := reflect.ValueOf(r).Elem()
	t := v.Type()
	for i := 0; i < v.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		name := field.Name
		if tag := field.Tag.Get("json"); tag != "" {
			name = strings.Split(tag, ",")[0]
		}
		if name == "" || name == "-" {
			continue
		}
		wire[name] = v.Field(i).Interface()
	}
	wire["device_key"] = r.GetDeviceKey()
	wire["device_label"] = nullableString(r.GetDeviceLabel())
	wire["device_type"] = r.GetDeviceType()
	wire["event_detail"] = r.GetEventDetail()
	wire["is_input"] = true
	wire["is_output"] = false
	return msgpack.Marshal(wire)
}

func (r *Ring) MarshalJSON() ([]byte, error) {
	if r == nil {
		return json.Marshal(nil)
	}
	wire := make(map[string]interface{})
	v := reflect.ValueOf(r).Elem()
	t := v.Type()
	for i := 0; i < v.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		name := field.Name
		if tag := field.Tag.Get("json"); tag != "" {
			name = strings.Split(tag, ",")[0]
		}
		if name == "" || name == "-" {
			continue
		}
		wire[name] = v.Field(i).Interface()
	}
	wire["device_key"] = r.GetDeviceKey()
	wire["device_label"] = nullableString(r.GetDeviceLabel())
	wire["device_type"] = r.GetDeviceType()
	wire["event_detail"] = r.GetEventDetail()
	wire["is_input"] = true
	wire["is_output"] = false
	return json.Marshal(wire)
}

// UnmarshalJSON mirrors Jackson's tolerant coercion: ring-mqtt sends numbers
// for some fields the Java model declares as String (for example
// auxBatteryLevel), and ignores unknown properties.
func (r *Ring) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	decodeStringField(raw, "ArmedBy", &r.ArmedBy)
	decodeStringField(raw, "ArmedTime", &r.ArmedTime)
	decodeStringField(raw, "DisarmedBy", &r.DisarmedBy)
	decodeStringField(raw, "DisarmedTime", &r.DisarmedTime)
	decodeStringField(raw, "acStatus", &r.AcStatus)
	decodeStringField(raw, "alarmState", &r.AlarmState)
	decodeStringField(raw, "alarmClearedBy", &r.AlarmClearedBy)
	decodeStringField(raw, "alarmClearedTime", &r.AlarmClearedTime)
	decodeStringField(raw, "auxBatteryLevel", &r.AuxBatteryLevel)
	decodeStringField(raw, "auxBatteryStatus", &r.AuxBatteryStatus)
	decodeStringField(raw, "batteryStatus", &r.BatteryStatus)
	decodeStringField(raw, "chirps", &r.Chirps)
	decodeStringField(raw, "commStatus", &r.CommStatus)
	decodeStringField(raw, "entrySecondsLeft", &r.EntrySecondsLeft)
	decodeStringField(raw, "exitSecondsLeft", &r.ExitSecondsLeft)
	decodeStringField(raw, "firmwareStatus", &r.FirmwareStatus)
	decodeStringField(raw, "lastArmedBy", &r.LastArmedBy)
	decodeStringField(raw, "lastArmedTime", &r.LastArmedTime)
	decodeStringField(raw, "lastDisarmedBy", &r.LastDisarmedBy)
	decodeStringField(raw, "lastDisarmedTime", &r.LastDisarmedTime)
	decodeStringField(raw, "lastCommTime", &r.LastCommTime)
	decodeStringField(raw, "lastUpdate", &r.LastUpdate)
	decodeStringField(raw, "linkQuality", &r.LinkQuality)
	decodeStringField(raw, "powerSave", &r.PowerSave)
	decodeStringField(raw, "serialNumber", &r.SerialNumber)
	decodeStringField(raw, "tamperStatus", &r.TamperStatus)
	decodeStringField(raw, "targetState", &r.TargetState)
	decodeStringField(raw, "wirelessNetwork", &r.WirelessNetwork)
	decodeStringField(raw, "message_type", &r.MessageType)
	decodeIntPtrField(raw, "batteryLevel", &r.BatteryLevel)
	decodeIntPtrField(raw, "batteryLife", &r.BatteryLife)
	decodeIntPtrField(raw, "batteryLife2", &r.BatteryLife2)
	decodeIntPtrField(raw, "wirelessSignal", &r.WirelessSignal)
	decodeFloatField(raw, "brightness", &r.Brightness)
	decodeFloatField(raw, "maxVolume", &r.MaxVolume)
	decodeFloatField(raw, "volume", &r.Volume)
	if v, ok := raw["image"]; ok && string(v) != "null" {
		var b []byte
		if err := json.Unmarshal(v, &b); err == nil {
			r.Image = b
		}
	}
	return nil
}

func decodeStringField(raw map[string]json.RawMessage, key string, target *string) {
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

func decodeIntPtrField(raw map[string]json.RawMessage, key string, target **int) {
	v, ok := raw[key]
	if !ok || string(v) == "null" {
		return
	}
	var n int
	if err := json.Unmarshal(v, &n); err == nil {
		*target = &n
		return
	}
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		if parsed, err := strconv.Atoi(s); err == nil {
			*target = &parsed
		}
	}
}

func decodeFloatField(raw map[string]json.RawMessage, key string, target *float64) {
	v, ok := raw[key]
	if !ok || string(v) == "null" {
		return
	}
	var f float64
	if err := json.Unmarshal(v, &f); err == nil {
		*target = f
		return
	}
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		if parsed, err := strconv.ParseFloat(s, 64); err == nil {
			*target = parsed
		}
	}
}

func nullableString(v string) interface{} {
	if v == "" {
		return nil
	}
	return v
}
