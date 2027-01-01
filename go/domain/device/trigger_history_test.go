package device

import (
	"testing"
	"time"
)

func TestTriggerHistoryBasic(t *testing.T) {
	th := NewTriggerHistory()
	th.Triggered("d1")
	if th.LastTriggered("d1") == nil {
		t.Fatal("expected last triggered")
	}
	if !th.IsMultiTriggered("d1", 1, 10) {
		t.Fatal("expected multi triggered")
	}
	th.UnTriggered("d1")
	if th.GetTriggeredDuration("d1") != nil {
		t.Fatal("expected nil duration")
	}
	_ = time.Second
}
