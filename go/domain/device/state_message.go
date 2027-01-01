package device

import (
	"time"
)

type DeviceList []Device

func (DeviceList) Add(Device) { panic("UnsupportedOperationException") }

type State struct {
	Timestamp   string     `json:"timestamp" msgpack:"timestamp"`
	Inputs      DeviceList `json:"inputs" msgpack:"inputs"`
	Outputs     DeviceList `json:"outputs" msgpack:"outputs"`
	Traceparent string     `json:"traceparent" msgpack:"traceparent"`
	Baggage     string     `json:"baggage" msgpack:"baggage"`
	CreatedTime time.Time  `json:"-"`
}

func NewState(inputs []Device) *State {
	s := &State{}
	if inputs != nil {
		cp := make(DeviceList, len(inputs))
		copy(cp, inputs)
		s.Inputs = cp
	}
	return s
}

func (s *State) GetInputs() DeviceList {
	if s.Inputs == nil {
		return nil
	}
	cp := make(DeviceList, len(s.Inputs))
	copy(cp, s.Inputs)
	return cp
}
func (s *State) GetOutputs() DeviceList {
	if s.Outputs == nil {
		return nil
	}
	cp := make(DeviceList, len(s.Outputs))
	copy(cp, s.Outputs)
	return cp
}
func (s *State) GetTraceparent() string { return s.Traceparent }
func (s *State) GetBaggage() string     { return s.Baggage }
func (s *State) GetTimestamp() time.Time {
	if !s.CreatedTime.IsZero() {
		return s.CreatedTime
	}
	if s.Timestamp != "" {
		for _, layout := range []string{"2006-01-02T15:04:05.000000-0700", time.RFC3339} {
			if t, err := time.Parse(layout, s.Timestamp); err == nil {
				return t
			}
		}
	}
	return time.Now()
}
func (s *State) String() string {
	return "State [timestamp=" + s.Timestamp + ", inputs=" + "..." + ", outputs=" + "..." + "]"
}
