package device

import (
	"testing"
	"time"
)

func TestState(t *testing.T) {
	st := &State{}
	st.Timestamp = "2024-01-15T10:30:45.123456+0000"
	got := st.GetTimestamp()
	want := time.Date(2024, 1, 15, 10, 30, 45, 123456000, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("got %v want %v", got, want)
	}

	st2 := &State{Timestamp: "not-a-timestamp"}
	before := time.Now().Add(-5 * time.Second)
	if !st2.GetTimestamp().After(before) {
		t.Fatal("fallback")
	}
	if new(State).GetTimestamp().IsZero() {
		t.Fatal("missing")
	}
	created := time.Unix(1600000000, 0)
	st3 := &State{Timestamp: "2024-01-15T10:30:45.123456+0000", CreatedTime: created}
	if !st3.GetTimestamp().Equal(created) {
		t.Fatal("created")
	}

	inputs := []Device{{DeviceLabel: "d1"}}
	state := NewState(inputs)
	inputs = append(inputs, Device{})
	if len(state.GetInputs()) != 1 {
		t.Fatal("copy")
	}
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected panic")
			}
		}()
		state.GetInputs().Add(Device{})
	}()
	st4 := &State{}
	if st4.GetInputs() != nil || st4.GetOutputs() != nil {
		t.Fatal("null")
	}
	st5 := NewState([]Device{{}})
	if s := st5.String(); !contains(s, "inputs=") {
		t.Fatalf("s=%s", s)
	}
}
