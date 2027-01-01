package device

import (
	"time"
)

type State struct {
	Timestamp   string    `json:"timestamp" msgpack:"timestamp"`
	Inputs      []Device  `json:"inputs" msgpack:"inputs"`
	Outputs     []Device  `json:"outputs" msgpack:"outputs"`
	Traceparent string    `json:"traceparent" msgpack:"traceparent"`
	Baggage     string    `json:"baggage" msgpack:"baggage"`
	CreatedTime time.Time `json:"-"`
}

func (s *State) GetInputs() []Device {
	if s.Inputs == nil {
		return nil
	}
	cp := make([]Device, len(s.Inputs))
	copy(cp, s.Inputs)
	return cp
}
func (s *State) GetOutputs() []Device {
	if s.Outputs == nil {
		return nil
	}
	cp := make([]Device, len(s.Outputs))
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
		// best-effort RFC3339
		if t, err := time.Parse(time.RFC3339, s.Timestamp); err == nil {
			return t
		}
	}
	return time.Now()
}
