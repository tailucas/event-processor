package device

import (
	"fmt"
	"strings"

	"github.com/tailucas/event-processor/domain/config"
)

type Sensor struct {
	Device
	NormalValue *int   `json:"normal_value" msgpack:"normal_value"`
	Active      *bool  `json:"active" msgpack:"active"`
	InputLabel  string `json:"input_label" msgpack:"input_label"`
}

func (s *Sensor) GetDeviceType() string { return "sensor" }
func (s *Sensor) GetType() Type         { return TypeSensor }
func (s *Sensor) IsActive() bool {
	if s.Active == nil {
		return false
	}
	return *s.Active
}
func (s *Sensor) WouldTriggerOutput(ic *config.InputConfig) bool {
	s.TriggerStateDescription = fmt.Sprintf("%s sample value %v outside normal value %v", s.InputLabel, s.SampleValue, s.NormalValue)
	return s.IsActive()
}
func (s *Sensor) UpdateFrom(common *Device) {
	s.DeviceID = common.DeviceID
	s.Location = common.Location
	if s.Location == "" {
		s.Location = common.InputLocation
	}
	s.DeviceKey = capitalizeFully(s.Location + " " + s.InputLabel)
	s.Timestamp = common.Timestamp
	s.Uptime = common.Uptime
	s.Type = common.Type
	s.MessageType = common.MessageType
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
