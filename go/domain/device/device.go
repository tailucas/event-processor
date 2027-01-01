package device

import (
	"strings"
	"time"

	config "github.com/tailucas/event-processor/domain/config"
)

type Type string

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
	// simplified: no WordUtils
	if d.DeviceLabel != "" {
		if d.Location != "" {
			return d.Location + " " + d.DeviceLabel
		}
		return d.DeviceLabel
	}
	if d.DeviceType != "" {
		if d.Location != "" {
			return d.Location + " " + d.DeviceType
		}
	}
	return ""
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
	return string(d.GetType())
}

func (d *Device) GetTypeName() string { return d.Type }
func (d *Device) GetType() Type {
	if d.Type == "" {
		return TypeBase
	}
	t := d.Type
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
	}
	return TypeBase
}

func (d *Device) IsHeartbeat() bool {
	return d.MessageType == "heartbeat"
}

func (d *Device) GetTimestamp() time.Time {
	if d.Timestamp == nil {
		return time.Now()
	}
	return time.Unix(*d.Timestamp, 0)
}

func (d *Device) GetDeviceByType() *Device {
	switch d.GetType() {
	case TypeCamera:
		c := *d
		return &c
	case TypeDetector:
		dd := *d
		return &dd
	default:
		return d
	}
}

func (d *Device) WouldTriggerOutput(ic *config.InputConfig) bool {
	// minimal: detector active states
	switch d.GetType() {
	case TypeDetector:
		st := strings.ToLower(d.State)
		return st == "active" || st == "on" || st == "triggered"
	case TypeCamera:
		return len(d.Image) > 0
	case TypeSensor:
		// simplified: active flag not tracked; treat sample presence
		return d.SampleValue != nil
	}
	return false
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
