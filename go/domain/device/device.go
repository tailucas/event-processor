package device

import (
	"encoding/json"
	"github.com/vmihailenco/msgpack/v5"
	"reflect"
	"strings"
	"time"

	config "github.com/tailucas/event-processor/domain/config"
)

type Type string

func (t Type) String() string { return string(t) }

const (
	TypeBase     Type = "base"
	TypeCamera   Type = "camera"
	TypeContact  Type = "contact"
	TypeMeter    Type = "meter"
	TypeDetector Type = "detector"
	TypeSensor   Type = "sensor"
)

type Device struct {
	DeviceID       string   `json:"device_id" msgpack:"device_id"`
	DeviceKey      string   `json:"device_key" msgpack:"device_key"`
	DeviceLabel    string   `json:"device_label" msgpack:"device_label"`
	DeviceType     string   `json:"device_type" msgpack:"device_type"`
	EventDetail    string   `json:"event_detail" msgpack:"event_detail"`
	MessageType    string   `json:"message_type" msgpack:"message_type"`
	State          string   `json:"state" msgpack:"state"`
	GroupName      string   `json:"group_name" msgpack:"group_name"`
	Location       string   `json:"location" msgpack:"location"`
	Image          []byte   `json:"image" msgpack:"image"`
	ImageTimestamp string   `json:"image_timestamp" msgpack:"image_timestamp"`
	InputLocation  string   `json:"input_location" msgpack:"input_location"`
	Name           string   `json:"name" msgpack:"name"`
	SampleValue    *float64 `json:"sample_value" msgpack:"sample_value"`
	StorageURL     string   `json:"storage_url" msgpack:"storage_url"`
	StoragePath    string   `json:"storage_path" msgpack:"storage_path"`
	Type           string   `json:"type" msgpack:"type"`
	Timestamp      *int64   `json:"timestamp" msgpack:"timestamp"`
	Uptime         *int     `json:"uptime" msgpack:"uptime"`
	Active         *bool    `json:"active" msgpack:"active"`
	// runtime
	Config                  interface{} `json:"-" msgpack:"-"`
	TriggerStateDescription string      `json:"-" msgpack:"-"`
}

func (d *Device) GetDeviceKey() string {
	if d.DeviceKey != "" {
		return d.DeviceKey
	}
	devType := d.GetDeviceType()
	var key string
	if d.DeviceLabel != "" {
		if d.Location != "" {
			key = capitalizeFully(d.Location + " " + d.DeviceLabel)
		} else {
			key = d.DeviceLabel
		}
	} else if devType != "" {
		loc := d.Location
		if loc == "" {
			loc = "null"
		}
		key = capitalizeFully(loc + " " + devType)
	} else {
		key = ""
	}
	d.DeviceKey = key
	return key
}

func (d *Device) GetDeviceLabel() string {
	if d.DeviceLabel != "" {
		return d.DeviceLabel
	}
	return d.GetDeviceKey()
}

func (d *Device) GetDeviceType() string {
	if d.DeviceType != "" {
		return d.DeviceType
	}
	legacyType := d.GetType().String()
	// Java logs warning; keep parity-ish
	_ = legacyType
	t := d.GetType()
	if t == TypeBase {
		return "base"
	}
	return strings.ToLower(string(t))
}

func (d *Device) GetTypeName() string { return d.Type }
func (d *Device) GetType() Type {
	if d.Type == "" {
		return TypeBase
	}
	t := strings.ToLower(d.Type)
	if len(t) >= 8 && t[len(t)-8:] == "detector" {
		return TypeDetector
	}
	switch t {
	case "camera":
		return TypeCamera
	case "contact":
		return TypeContact
	case "meter":
		return TypeMeter
	case "detector":
		return TypeDetector
	case "sensor":
		return TypeSensor
	case "base":
		return TypeBase
	default:
		panic("IllegalStateException: " + d.Type)
	}
}

func (d *Device) IsHeartbeat() bool {
	return strings.EqualFold(d.MessageType, "heartbeat")
}

func (d *Device) GetTimestamp() time.Time {
	if d.Timestamp == nil {
		return time.Now()
	}
	return time.Unix(*d.Timestamp, 0)
}

func (d *Device) GetDeviceByType() *Device {
	switch d.GetType() {
	case TypeBase:
		return d
	case TypeCamera:
		c := *d
		return &c
	case TypeDetector:
		dd := *d
		return &dd
	default:
		return nil
	}
}

func (d *Device) WouldTriggerOutput(ic *config.InputConfig) bool {
	panic("UnsupportedOperationException: Missing override on 'wouldTriggerOutput'")
}

func (d *Device) IsActive() bool {
	if d.Active == nil {
		return false
	}
	return *d.Active
}

func (d *Device) CarriesEvent() bool { return false }

func (d *Device) GetGroupName() string   { return d.GroupName }
func (d *Device) GetLocation() string    { return d.Location }
func (d *Device) GetMessageType() string { return d.MessageType }

func (d *Device) GetTriggerStateDescription() string {
	if d.TriggerStateDescription == "" {
		return "unspecified"
	}
	return d.TriggerStateDescription
}

func (d *Device) lastTriggered() time.Time {
	panic("UnsupportedOperationException: Missing override on 'lastTriggered'")
}
func (d *Device) triggerGroup() []*Device {
	panic("UnsupportedOperationException: Missing override on 'triggerGroup'")
}
func (d *Device) GetImage() []byte {
	if d.Image == nil {
		return nil
	}
	cp := make([]byte, len(d.Image))
	copy(cp, d.Image)
	return cp
}

func capitalizeFully(s string) string {
	parts := strings.Fields(s)
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + strings.ToLower(p[1:])
		}
	}
	return strings.Join(parts, " ")
}

func (d *Device) GetUptimeSeconds() int64 {
	if d.Timestamp == nil || d.Uptime == nil {
		return 0
	}
	return *d.Timestamp - int64(*d.Uptime)
}
func (d *Device) String() string {
	return "Device [device_key=" + d.GetDeviceKey() + ", device_id=" + d.DeviceID + ", device_label=" + d.DeviceLabel + ", location=" + d.Location + "]"
}

func (d *Device) IsInput() bool  { return true }
func (d *Device) IsOutput() bool { return false }

func (d *Device) GetConfig() interface{} { return nil }
func (d *Device) LastTriggered() time.Time {
	panic("UnsupportedOperationException: Missing override on 'lastTriggered'")
}
func (d *Device) TriggerGroup() []*Device {
	panic("UnsupportedOperationException: Missing override on 'triggerGroup'")
}

func (d *Device) MarshalMsgpack() ([]byte, error) {
	if d == nil {
		return msgpack.Marshal(nil)
	}
	wire := make(map[string]interface{})
	v := reflect.ValueOf(d).Elem()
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
	wire["device_key"] = d.GetDeviceKey()
	wire["device_label"] = d.GetDeviceLabel()
	wire["device_type"] = d.GetDeviceType()
	wire["is_input"] = true
	wire["is_output"] = false
	return msgpack.Marshal(wire)
}

func (d *Device) MarshalJSON() ([]byte, error) {
	if d == nil {
		return json.Marshal(nil)
	}
	wire := make(map[string]interface{})
	v := reflect.ValueOf(d).Elem()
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
	wire["device_key"] = d.GetDeviceKey()
	wire["device_label"] = d.GetDeviceLabel()
	wire["device_type"] = d.GetDeviceType()
	wire["is_input"] = true
	wire["is_output"] = false
	return json.Marshal(wire)
}
